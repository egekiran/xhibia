package grpcclient

import (
	"context"
	"fmt"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/pb/paymentv1"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type PaymentIntentInput struct {
	IdempotencyKey string
	EventID        uuid.UUID
	OrderID        uuid.UUID
	UserID         uuid.UUID
	AmountMinor    int64
	Currency       string
}

type PaymentResult struct {
	PaymentID     uuid.UUID
	Status        paymentv1.PaymentStatus
	FailureReason string
}

type RefundPaymentInput struct {
	TransactionID  uuid.UUID
	IdempotencyKey string
	Reason         string
}

type RefundPaymentResult struct {
	RefundID            string
	Status              string
	RefundedAmountMinor int64
	Currency            string
}

type PaymentClient struct {
	conn    *grpc.ClientConn
	client  paymentv1.PaymentServiceClient
	timeout time.Duration
}

func NewPaymentClient(addr string, timeout time.Duration) (*PaymentClient, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("create payment gRPC client for %s: %w", addr, err)
	}

	return &PaymentClient{
		conn:    conn,
		client:  paymentv1.NewPaymentServiceClient(conn),
		timeout: timeout,
	}, nil
}

func (c *PaymentClient) Close() error {
	return c.conn.Close()
}

func (c *PaymentClient) CreatePaymentIntent(ctx context.Context, input PaymentIntentInput) (PaymentResult, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.CreatePaymentIntent(rpcCtx, &paymentv1.CreatePaymentIntentRequest{
		IdempotencyKey: input.IdempotencyKey,
		EventId:        input.EventID.String(),
		OrderId:        input.OrderID.String(),
		UserId:         input.UserID.String(),
		AmountMinor:    input.AmountMinor,
		Currency:       input.Currency,
	})
	if err != nil {
		return PaymentResult{}, fmt.Errorf("gRPC CreatePaymentIntent: %w", err)
	}

	return parsePaymentResponse(resp)
}

func (c *PaymentClient) GetPaymentStatus(ctx context.Context, paymentID uuid.UUID) (PaymentResult, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.GetPaymentStatus(rpcCtx, &paymentv1.GetPaymentStatusRequest{
		PaymentId: paymentID.String(),
	})
	if err != nil {
		return PaymentResult{}, fmt.Errorf("gRPC GetPaymentStatus: %w", err)
	}

	return parsePaymentResponse(resp)
}

func (c *PaymentClient) RefundPayment(ctx context.Context, input RefundPaymentInput) (RefundPaymentResult, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.RefundPayment(rpcCtx, &paymentv1.RefundPaymentRequest{
		TransactionId:  input.TransactionID.String(),
		IdempotencyKey: input.IdempotencyKey,
		Reason:         input.Reason,
	})
	if err != nil {
		return RefundPaymentResult{}, fmt.Errorf("gRPC RefundPayment: %w", err)
	}

	return RefundPaymentResult{
		RefundID:            resp.GetRefundId(),
		Status:              resp.GetStatus(),
		RefundedAmountMinor: resp.GetRefundedAmountMinor(),
		Currency:            resp.GetCurrency(),
	}, nil
}

func parsePaymentResponse(resp *paymentv1.PaymentResponse) (PaymentResult, error) {
	paymentID, err := uuid.Parse(resp.GetPaymentId())
	if err != nil {
		return PaymentResult{}, fmt.Errorf("invalid payment_id returned by payment-service: %w", err)
	}
	return PaymentResult{
		PaymentID:     paymentID,
		Status:        resp.GetStatus(),
		FailureReason: resp.GetFailureReason(),
	}, nil
}
