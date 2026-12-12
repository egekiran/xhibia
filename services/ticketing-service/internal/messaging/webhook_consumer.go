package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

type WebhookEventHandler func(ctx context.Context, eventID uuid.UUID, eventType string, rawBody []byte) error

type WebhookConsumerConfig struct {
	URL         string
	Exchange    string
	DLX         string
	Queue       string
	DLQ         string
	RoutingKeys []string
	Prefetch    int
}

type WebhookConsumer struct {
	cfg     WebhookConsumerConfig
	handler WebhookEventHandler
	logger  *slog.Logger
}

func NewWebhookConsumer(cfg WebhookConsumerConfig, handler WebhookEventHandler, logger *slog.Logger) *WebhookConsumer {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Prefetch <= 0 {
		cfg.Prefetch = 10
	}
	return &WebhookConsumer{
		cfg:     cfg,
		handler: handler,
		logger:  logger,
	}
}

// Run consumes subscribed webhook domain events until ctx is cancelled, reconnecting on broker drops.
func (c *WebhookConsumer) Run(ctx context.Context) {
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
			c.logger.Warn("webhook consumer disconnected; retrying",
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

func (c *WebhookConsumer) consumeOnce(ctx context.Context) error {
	conn, err := amqp.DialConfig(c.cfg.URL, amqp.Config{
		Dial: amqp.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq webhook consumer: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, amqp.ErrClosed) {
			c.logger.Warn("failed to close webhook consumer rabbitmq connection", "error", closeErr)
		}
	}()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open webhook consumer rabbitmq channel: %w", err)
	}
	defer func() {
		if closeErr := ch.Close(); closeErr != nil && !errors.Is(closeErr, amqp.ErrClosed) {
			c.logger.Warn("failed to close webhook consumer rabbitmq channel", "error", closeErr)
		}
	}()

	if err := c.declareTopology(ch); err != nil {
		return err
	}

	if err := ch.Qos(c.cfg.Prefetch, 0, false); err != nil {
		return fmt.Errorf("set webhook consumer qos: %w", err)
	}

	deliveries, err := ch.Consume(
		c.cfg.Queue,
		"ticketing-outbound-webhooks",
		false, // manual ack
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("start consuming webhook queue %s: %w", c.cfg.Queue, err)
	}

	c.logger.Info("outbound webhook consumer started",
		"exchange", c.cfg.Exchange,
		"queue", c.cfg.Queue,
		"routing_keys", c.cfg.RoutingKeys,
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
				return errors.New("rabbitmq webhook deliveries channel closed")
			}
			c.handleDelivery(ctx, msg)
		}
	}
}

func (c *WebhookConsumer) declareTopology(ch *amqp.Channel) error {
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
	for _, key := range c.cfg.RoutingKeys {
		if err := ch.QueueBind(c.cfg.Queue, key, c.cfg.Exchange, false, nil); err != nil {
			return fmt.Errorf("bind queue %s to %s/%s: %w", c.cfg.Queue, c.cfg.Exchange, key, err)
		}
	}
	return nil
}

type webhookEventEnvelope struct {
	EventID   string `json:"event_id"`
	EventType string `json:"event_type"`
}

// ProcessMessage parses the event_id & event_type envelope and invokes the webhook dispatcher handler.
// Returns (shouldDeadLetter, err).
func (c *WebhookConsumer) ProcessMessage(ctx context.Context, routingKey string, body []byte) (bool, error) {
	var env webhookEventEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return true, fmt.Errorf("unmarshal webhook event envelope: %w", err)
	}

	eventID, err := uuid.Parse(strings.TrimSpace(env.EventID))
	if err != nil {
		return true, fmt.Errorf("invalid event_id in webhook event: %w", err)
	}

	eventType := strings.TrimSpace(env.EventType)
	if eventType == "" {
		eventType = strings.TrimSpace(routingKey)
	}
	if eventType == "" {
		return true, errors.New("missing event_type in webhook event")
	}

	dispatchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	if err := c.handler(dispatchCtx, eventID, eventType, body); err != nil {
		return false, err
	}
	return false, nil
}

func (c *WebhookConsumer) handleDelivery(ctx context.Context, msg amqp.Delivery) {
	deadLetter, err := c.ProcessMessage(ctx, msg.RoutingKey, msg.Body)
	if err == nil {
		if ackErr := msg.Ack(false); ackErr != nil {
			c.logger.Warn("failed to ack webhook event message", "error", ackErr)
		}
		return
	}

	requeue := !deadLetter && !msg.Redelivered
	c.logger.Error("failed to process webhook event message",
		"routing_key", msg.RoutingKey,
		"requeue", requeue,
		"dead_letter", !requeue,
		"error", err,
	)
	if nackErr := msg.Nack(false, requeue); nackErr != nil {
		c.logger.Warn("failed to nack webhook event message", "error", nackErr)
	}
}
