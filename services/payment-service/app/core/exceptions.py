from __future__ import annotations


class PaymentDomainError(Exception):
    """Base domain exception for payment-service."""


class PaymentNotFoundError(PaymentDomainError):
    """Raised when a payment cannot be located."""


class InvalidPaymentStateError(PaymentDomainError):
    """Raised when a payment state transition is not permitted."""


class InvalidPaymentInputError(PaymentDomainError):
    """Raised when payment input fails domain validation."""


class PaymentForbiddenError(PaymentDomainError):
    """Raised when an authenticated actor lacks permission to access a payment."""


class InvalidTokenError(PaymentDomainError):
    """Raised when a JWT cannot be verified."""
