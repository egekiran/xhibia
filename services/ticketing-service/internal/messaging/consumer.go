package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	amqp "github.com/rabbitmq/amqp091-go"
)

type ExhibitorPassHandler func(ctx context.Context, payload domain.ExhibitorPassRequestedEvent) error

type ConsumerConfig struct {
	URL        string
	Exchange   string
	DLX        string
	Queue      string
	DLQ        string
	RoutingKey string
	Prefetch   int
}

type ExhibitorPassConsumer struct {
	cfg     ConsumerConfig
	handler ExhibitorPassHandler
	logger  *slog.Logger
}

func NewExhibitorPassConsumer(cfg ConsumerConfig, handler ExhibitorPassHandler, logger *slog.Logger) *ExhibitorPassConsumer {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Prefetch <= 0 {
		cfg.Prefetch = 10
	}
	return &ExhibitorPassConsumer{
		cfg:     cfg,
		handler: handler,
		logger:  logger,
	}
}

// Run consumes exhibitor.pass_requested messages until ctx is cancelled, reconnecting on broker drops.
func (c *ExhibitorPassConsumer) Run(ctx context.Context) {
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.consumeOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.logger.Warn("exhibitor pass consumer disconnected; retrying",
				"queue", c.cfg.Queue,
				"error", err,
				"retry_in", backoff.String(),
			)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (c *ExhibitorPassConsumer) consumeOnce(ctx context.Context) error {
	conn, err := amqp.DialConfig(c.cfg.URL, amqp.Config{
		Dial: amqp.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq consumer: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, amqp.ErrClosed) {
			c.logger.Warn("failed to close consumer rabbitmq connection", "error", closeErr)
		}
	}()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open consumer rabbitmq channel: %w", err)
	}
	defer func() {
		if closeErr := ch.Close(); closeErr != nil && !errors.Is(closeErr, amqp.ErrClosed) {
			c.logger.Warn("failed to close consumer rabbitmq channel", "error", closeErr)
		}
	}()

	if err := c.declareTopology(ch); err != nil {
		return err
	}

	if err := ch.Qos(c.cfg.Prefetch, 0, false); err != nil {
		return fmt.Errorf("set consumer qos: %w", err)
	}

	deliveries, err := ch.Consume(
		c.cfg.Queue,
		"ticketing-exhibitor-passes",
		false, // manual ack
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("start consuming queue %s: %w", c.cfg.Queue, err)
	}

	c.logger.Info("exhibitor pass consumer started",
		"exchange", c.cfg.Exchange,
		"queue", c.cfg.Queue,
		"routing_key", c.cfg.RoutingKey,
	)

	connCloseCh := conn.NotifyClose(make(chan *amqp.Error, 1))

	for {
		select {
		case <-ctx.Done():
			return nil
		case amqpErr := <-connCloseCh:
			if amqpErr != nil {
				return fmt.Errorf("rabbitmq connection closed: %w", amqpErr)
			}
			return errors.New("rabbitmq connection closed")
		case msg, ok := <-deliveries:
			if !ok {
				return errors.New("rabbitmq deliveries channel closed")
			}
			c.handleDelivery(ctx, msg)
		}
	}
}

func (c *ExhibitorPassConsumer) declareTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(c.cfg.Exchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %s: %w", c.cfg.Exchange, err)
	}
	if err := ch.ExchangeDeclare(c.cfg.DLX, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlx %s: %w", c.cfg.DLX, err)
	}
	if _, err := ch.QueueDeclare(c.cfg.DLQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq %s: %w", c.cfg.DLQ, err)
	}
	if err := ch.QueueBind(c.cfg.DLQ, c.cfg.DLQ, c.cfg.DLX, false, nil); err != nil {
		return fmt.Errorf("bind dlq %s: %w", c.cfg.DLQ, err)
	}
	args := amqp.Table{
		"x-dead-letter-exchange":    c.cfg.DLX,
		"x-dead-letter-routing-key": c.cfg.DLQ,
	}
	if _, err := ch.QueueDeclare(c.cfg.Queue, true, false, false, false, args); err != nil {
		return fmt.Errorf("declare queue %s: %w", c.cfg.Queue, err)
	}
	if err := ch.QueueBind(c.cfg.Queue, c.cfg.RoutingKey, c.cfg.Exchange, false, nil); err != nil {
		return fmt.Errorf("bind queue %s to %s/%s: %w", c.cfg.Queue, c.cfg.Exchange, c.cfg.RoutingKey, err)
	}
	return nil
}

// ProcessBody parses and dispatches a single exhibitor.pass_requested JSON payload.
// Returns (shouldDeadLetter, err).
func (c *ExhibitorPassConsumer) ProcessBody(ctx context.Context, body []byte) (bool, error) {
	var payload domain.ExhibitorPassRequestedEvent
	if err := json.Unmarshal(body, &payload); err != nil {
		return true, fmt.Errorf("unmarshal exhibitor.pass_requested payload: %w", err)
	}

	handleCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := c.handler(handleCtx, payload); err != nil {
		if errors.Is(err, domain.ErrInvalidInput) {
			return true, err
		}
		return false, err
	}
	return false, nil
}

func (c *ExhibitorPassConsumer) handleDelivery(ctx context.Context, msg amqp.Delivery) {
	deadLetter, err := c.ProcessBody(ctx, msg.Body)
	if err == nil {
		if ackErr := msg.Ack(false); ackErr != nil {
			c.logger.Warn("failed to ack exhibitor pass message", "error", ackErr)
		}
		return
	}

	requeue := !deadLetter && !msg.Redelivered
	c.logger.Error("failed to process exhibitor.pass_requested message",
		"requeue", requeue,
		"dead_letter", !requeue,
		"error", err,
	)
	if nackErr := msg.Nack(false, requeue); nackErr != nil {
		c.logger.Warn("failed to nack exhibitor pass message", "error", nackErr)
	}
}
