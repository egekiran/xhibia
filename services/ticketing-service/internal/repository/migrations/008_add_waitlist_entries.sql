-- v1.1 Step 4C: Ticket Waitlist & FIFO Spot-Available Notification.
CREATE TABLE IF NOT EXISTS waitlist_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id UUID NOT NULL,
    ticket_type_id UUID NOT NULL REFERENCES ticket_types(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    attendee_name VARCHAR(150) NOT NULL,
    attendee_email VARCHAR(255) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'notified', 'cancelled')),
    notified_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_waitlist_active_unique
    ON waitlist_entries (ticket_type_id, user_id)
    WHERE status = 'waiting';

CREATE INDEX IF NOT EXISTS idx_waitlist_fifo_lookup
    ON waitlist_entries (ticket_type_id, status, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_waitlist_user_id
    ON waitlist_entries (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_waitlist_event_id
    ON waitlist_entries (event_id, created_at ASC);
