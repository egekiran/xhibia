use rusqlite::{params, Connection, OptionalExtension};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::fs;
use std::path::Path;
use std::sync::Mutex;

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct SnapshotPass {
    pub ticket_id: String,
    pub qr_token: String,
    pub attendee_name: String,
    pub attendee_email: String,
    pub attendee_company: Option<String>,
    pub attendee_title: Option<String>,
    pub ticket_type_name: String,
    pub badge_label: Option<String>,
    pub section: Option<String>,
    #[serde(default)]
    pub perks: Vec<String>,
    pub status: String,
    pub checked_in_at: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct OfflineCheckinBadge {
    pub ticket_id: String,
    pub event_id: String,
    pub attendee_name: String,
    pub attendee_email: String,
    pub attendee_company: Option<String>,
    pub attendee_title: Option<String>,
    pub ticket_type_name: String,
    pub section: Option<String>,
    pub perks: Vec<String>,
    pub badge_label: Option<String>,
    pub checked_in_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct OfflineCheckinResult {
    pub status: String,
    pub badge: Option<OfflineCheckinBadge>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct PendingCheckinRecord {
    pub qr_token: String,
    pub event_id: String,
    pub checked_in_at: String,
    pub created_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct OfflineStats {
    pub cached_count: usize,
    pub pending_count: usize,
}

pub struct OfflineDb {
    conn: Mutex<Connection>,
}

impl OfflineDb {
    pub fn open(path: &Path) -> Result<Self, String> {
        if let Some(parent) = path.parent() {
            fs::create_dir_all(parent)
                .map_err(|err| format!("Failed to prepare offline database directory: {err}"))?;
        }
        let conn = Connection::open(path)
            .map_err(|err| format!("Failed to open offline database: {err}"))?;
        Self::init_connection(conn)
    }

    #[cfg(test)]
    pub fn open_in_memory() -> Result<Self, String> {
        let conn = Connection::open_in_memory()
            .map_err(|err| format!("Failed to open in-memory offline database: {err}"))?;
        Self::init_connection(conn)
    }

    fn init_connection(conn: Connection) -> Result<Self, String> {
        conn.execute_batch(
            "
            PRAGMA journal_mode = WAL;
            PRAGMA synchronous = NORMAL;

            CREATE TABLE IF NOT EXISTS cached_passes (
                event_id TEXT NOT NULL,
                qr_token TEXT PRIMARY KEY,
                ticket_id TEXT NOT NULL,
                attendee_name TEXT NOT NULL,
                attendee_email TEXT NOT NULL,
                attendee_company TEXT NULL,
                attendee_title TEXT NULL,
                ticket_type_name TEXT NOT NULL,
                badge_label TEXT NULL,
                section TEXT NULL,
                perks_json TEXT NOT NULL DEFAULT '[]',
                status TEXT NOT NULL,
                checked_in_at TEXT NULL
            );

            CREATE INDEX IF NOT EXISTS idx_cached_passes_event_id
                ON cached_passes (event_id);

            CREATE TABLE IF NOT EXISTS pending_checkins (
                qr_token TEXT PRIMARY KEY,
                event_id TEXT NOT NULL,
                checked_in_at TEXT NOT NULL,
                created_at TEXT NOT NULL
            );

            CREATE INDEX IF NOT EXISTS idx_pending_checkins_event_created
                ON pending_checkins (event_id, created_at ASC);
            ",
        )
        .map_err(|err| format!("Failed to initialize offline database schema: {err}"))?;

        Ok(Self {
            conn: Mutex::new(conn),
        })
    }

    pub fn save_snapshot(
        &self,
        event_id: &str,
        passes: &[SnapshotPass],
    ) -> Result<OfflineStats, String> {
        let event_id = event_id.trim();
        if event_id.is_empty() {
            return Err("event_id is required.".to_string());
        }

        let mut conn = self
            .conn
            .lock()
            .map_err(|_| "Offline database lock poisoned.".to_string())?;
        let tx = conn
            .transaction()
            .map_err(|err| format!("Failed to begin snapshot transaction: {err}"))?;

        // Preserve any locally checked-in passes that have not synced to the server yet.
        let mut pending_map: HashMap<String, String> = HashMap::new();
        {
            let mut stmt = tx
                .prepare("SELECT qr_token, checked_in_at FROM pending_checkins WHERE event_id = ?1")
                .map_err(|err| format!("Failed to read pending check-ins: {err}"))?;
            let rows = stmt
                .query_map(params![event_id], |row| {
                    Ok((row.get::<_, String>(0)?, row.get::<_, String>(1)?))
                })
                .map_err(|err| format!("Failed to query pending check-ins: {err}"))?;
            for row in rows {
                let (token, ts) =
                    row.map_err(|err| format!("Failed to decode pending check-in: {err}"))?;
                pending_map.insert(token, ts);
            }
        }

        // Remove stale/cancelled passes for this event unless they still have a pending check-in.
        tx.execute(
            "DELETE FROM cached_passes
             WHERE event_id = ?1
               AND qr_token NOT IN (
                   SELECT qr_token FROM pending_checkins WHERE event_id = ?1
               )",
            params![event_id],
        )
        .map_err(|err| format!("Failed to prune stale cached passes: {err}"))?;

        {
            let mut upsert = tx
                .prepare(
                    "INSERT INTO cached_passes (
                        event_id, qr_token, ticket_id, attendee_name, attendee_email,
                        attendee_company, attendee_title, ticket_type_name, badge_label,
                        section, perks_json, status, checked_in_at
                    ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13)
                    ON CONFLICT(qr_token) DO UPDATE SET
                        event_id = excluded.event_id,
                        ticket_id = excluded.ticket_id,
                        attendee_name = excluded.attendee_name,
                        attendee_email = excluded.attendee_email,
                        attendee_company = excluded.attendee_company,
                        attendee_title = excluded.attendee_title,
                        ticket_type_name = excluded.ticket_type_name,
                        badge_label = excluded.badge_label,
                        section = excluded.section,
                        perks_json = excluded.perks_json,
                        status = excluded.status,
                        checked_in_at = excluded.checked_in_at",
                )
                .map_err(|err| format!("Failed to prepare snapshot upsert: {err}"))?;

            for pass in passes {
                let token = pass.qr_token.trim();
                if token.is_empty() {
                    continue;
                }
                let perks_json = serde_json::to_string(&pass.perks)
                    .map_err(|err| format!("Failed to encode pass perks: {err}"))?;

                let (effective_status, effective_checked_in_at) =
                    if let Some(local_ts) = pending_map.get(token) {
                        ("checked_in".to_string(), Some(local_ts.clone()))
                    } else {
                        (pass.status.clone(), pass.checked_in_at.clone())
                    };

                upsert
                    .execute(params![
                        event_id,
                        token,
                        pass.ticket_id,
                        pass.attendee_name,
                        pass.attendee_email,
                        pass.attendee_company,
                        pass.attendee_title,
                        pass.ticket_type_name,
                        pass.badge_label,
                        pass.section,
                        perks_json,
                        effective_status,
                        effective_checked_in_at,
                    ])
                    .map_err(|err| format!("Failed to upsert cached pass: {err}"))?;
            }
        }

        tx.commit()
            .map_err(|err| format!("Failed to commit snapshot transaction: {err}"))?;

        Self::stats_locked(&conn, event_id)
    }

    pub fn check_in_offline(
        &self,
        event_id: &str,
        qr_token: &str,
        checked_in_at: &str,
    ) -> Result<OfflineCheckinResult, String> {
        let event_id = event_id.trim();
        let token = qr_token.trim();
        let timestamp = checked_in_at.trim();
        if event_id.is_empty() || token.is_empty() {
            return Ok(OfflineCheckinResult {
                status: "not_found".to_string(),
                badge: None,
            });
        }

        let mut conn = self
            .conn
            .lock()
            .map_err(|_| "Offline database lock poisoned.".to_string())?;
        let tx = conn
            .transaction()
            .map_err(|err| format!("Failed to begin offline check-in transaction: {err}"))?;

        let existing: Option<(
            String,
            String,
            String,
            Option<String>,
            Option<String>,
            String,
            Option<String>,
            Option<String>,
            String,
            String,
        )> = tx
            .query_row(
                "SELECT ticket_id, attendee_name, attendee_email, attendee_company,
                        attendee_title, ticket_type_name, badge_label, section,
                        perks_json, status
                 FROM cached_passes
                 WHERE qr_token = ?1 AND event_id = ?2",
                params![token, event_id],
                |row| {
                    Ok((
                        row.get(0)?,
                        row.get(1)?,
                        row.get(2)?,
                        row.get(3)?,
                        row.get(4)?,
                        row.get(5)?,
                        row.get(6)?,
                        row.get(7)?,
                        row.get(8)?,
                        row.get(9)?,
                    ))
                },
            )
            .optional()
            .map_err(|err| format!("Failed to lookup cached pass: {err}"))?;

        let Some((
            ticket_id,
            attendee_name,
            attendee_email,
            attendee_company,
            attendee_title,
            ticket_type_name,
            badge_label,
            section,
            perks_json,
            status,
        )) = existing
        else {
            return Ok(OfflineCheckinResult {
                status: "not_found".to_string(),
                badge: None,
            });
        };

        if status == "checked_in" {
            return Ok(OfflineCheckinResult {
                status: "already_checked_in".to_string(),
                badge: None,
            });
        }

        if status != "issued" {
            return Ok(OfflineCheckinResult {
                status: "not_found".to_string(),
                badge: None,
            });
        }

        tx.execute(
            "UPDATE cached_passes
             SET status = 'checked_in', checked_in_at = ?1
             WHERE qr_token = ?2 AND event_id = ?3",
            params![timestamp, token, event_id],
        )
        .map_err(|err| format!("Failed to update cached pass status: {err}"))?;

        tx.execute(
            "INSERT OR IGNORE INTO pending_checkins (qr_token, event_id, checked_in_at, created_at)
             VALUES (?1, ?2, ?3, ?4)",
            params![token, event_id, timestamp, timestamp],
        )
        .map_err(|err| format!("Failed to enqueue pending check-in: {err}"))?;

        tx.commit()
            .map_err(|err| format!("Failed to commit offline check-in: {err}"))?;

        let perks: Vec<String> = serde_json::from_str(&perks_json).unwrap_or_default();

        Ok(OfflineCheckinResult {
            status: "ok".to_string(),
            badge: Some(OfflineCheckinBadge {
                ticket_id,
                event_id: event_id.to_string(),
                attendee_name,
                attendee_email,
                attendee_company,
                attendee_title,
                ticket_type_name,
                section,
                perks,
                badge_label,
                checked_in_at: timestamp.to_string(),
            }),
        })
    }

    pub fn mark_local_checked_in(
        &self,
        event_id: &str,
        qr_token: &str,
        checked_in_at: &str,
    ) -> Result<(), String> {
        let conn = self
            .conn
            .lock()
            .map_err(|_| "Offline database lock poisoned.".to_string())?;
        conn.execute(
            "UPDATE cached_passes
             SET status = 'checked_in', checked_in_at = ?1
             WHERE qr_token = ?2 AND event_id = ?3",
            params![checked_in_at.trim(), qr_token.trim(), event_id.trim()],
        )
        .map_err(|err| format!("Failed to mark local pass checked in: {err}"))?;
        Ok(())
    }

    pub fn list_pending_sync(&self, event_id: &str) -> Result<Vec<PendingCheckinRecord>, String> {
        let conn = self
            .conn
            .lock()
            .map_err(|_| "Offline database lock poisoned.".to_string())?;
        let mut stmt = conn
            .prepare(
                "SELECT qr_token, event_id, checked_in_at, created_at
                 FROM pending_checkins
                 WHERE event_id = ?1
                 ORDER BY created_at ASC",
            )
            .map_err(|err| format!("Failed to prepare pending sync query: {err}"))?;
        let rows = stmt
            .query_map(params![event_id.trim()], |row| {
                Ok(PendingCheckinRecord {
                    qr_token: row.get(0)?,
                    event_id: row.get(1)?,
                    checked_in_at: row.get(2)?,
                    created_at: row.get(3)?,
                })
            })
            .map_err(|err| format!("Failed to list pending check-ins: {err}"))?;

        let mut out = Vec::new();
        for row in rows {
            out.push(row.map_err(|err| format!("Failed to decode pending check-in: {err}"))?);
        }
        Ok(out)
    }

    pub fn mark_synced(
        &self,
        event_id: &str,
        qr_tokens: &[String],
    ) -> Result<OfflineStats, String> {
        let event_id = event_id.trim();
        let mut conn = self
            .conn
            .lock()
            .map_err(|_| "Offline database lock poisoned.".to_string())?;
        let tx = conn
            .transaction()
            .map_err(|err| format!("Failed to begin mark_synced transaction: {err}"))?;

        {
            let mut del = tx
                .prepare("DELETE FROM pending_checkins WHERE event_id = ?1 AND qr_token = ?2")
                .map_err(|err| format!("Failed to prepare pending delete: {err}"))?;
            for token in qr_tokens {
                let trimmed = token.trim();
                if trimmed.is_empty() {
                    continue;
                }
                del.execute(params![event_id, trimmed])
                    .map_err(|err| format!("Failed to delete synced check-in: {err}"))?;
            }
        }

        tx.commit()
            .map_err(|err| format!("Failed to commit mark_synced transaction: {err}"))?;

        Self::stats_locked(&conn, event_id)
    }

    pub fn get_offline_stats(&self, event_id: &str) -> Result<OfflineStats, String> {
        let conn = self
            .conn
            .lock()
            .map_err(|_| "Offline database lock poisoned.".to_string())?;
        Self::stats_locked(&conn, event_id.trim())
    }

    fn stats_locked(conn: &Connection, event_id: &str) -> Result<OfflineStats, String> {
        let cached_count: i64 = conn
            .query_row(
                "SELECT COUNT(*) FROM cached_passes WHERE event_id = ?1",
                params![event_id],
                |row| row.get(0),
            )
            .map_err(|err| format!("Failed to count cached passes: {err}"))?;
        let pending_count: i64 = conn
            .query_row(
                "SELECT COUNT(*) FROM pending_checkins WHERE event_id = ?1",
                params![event_id],
                |row| row.get(0),
            )
            .map_err(|err| format!("Failed to count pending check-ins: {err}"))?;

        Ok(OfflineStats {
            cached_count: cached_count.max(0) as usize,
            pending_count: pending_count.max(0) as usize,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_pass(ticket_id: &str, qr: &str, name: &str, status: &str) -> SnapshotPass {
        SnapshotPass {
            ticket_id: ticket_id.to_string(),
            qr_token: qr.to_string(),
            attendee_name: name.to_string(),
            attendee_email: format!("{ticket_id}@xhibia.test"),
            attendee_company: Some("Acme Labs".to_string()),
            attendee_title: Some("Engineer".to_string()),
            ticket_type_name: "VIP Pass".to_string(),
            badge_label: Some("VIP".to_string()),
            section: Some("Hall A".to_string()),
            perks: vec!["Lounge".to_string(), "Wi-Fi".to_string()],
            status: status.to_string(),
            checked_in_at: None,
        }
    }

    #[test]
    fn offline_checkin_duplicate_and_sync_lifecycle() {
        let db = OfflineDb::open_in_memory().expect("open in-memory db");
        let event_id = "event-1";

        let stats = db
            .save_snapshot(
                event_id,
                &[
                    sample_pass("t-1", "qr-1", "Ada Lovelace", "issued"),
                    sample_pass("t-2", "qr-2", "Grace Hopper", "checked_in"),
                ],
            )
            .expect("save snapshot");
        assert_eq!(
            stats,
            OfflineStats {
                cached_count: 2,
                pending_count: 0,
            }
        );

        // Wrong event or unknown QR -> not_found.
        let wrong_event = db
            .check_in_offline("event-other", "qr-1", "2026-12-12T10:00:00Z")
            .expect("check wrong event");
        assert_eq!(wrong_event.status, "not_found");
        assert!(wrong_event.badge.is_none());

        // Already checked-in pass -> already_checked_in.
        let already = db
            .check_in_offline(event_id, "qr-2", "2026-12-12T10:00:00Z")
            .expect("check already checked in");
        assert_eq!(already.status, "already_checked_in");

        // Valid issued pass -> ok + badge payload + queued in pending_checkins.
        let ok = db
            .check_in_offline(event_id, "qr-1", "2026-12-12T10:05:00Z")
            .expect("offline check-in");
        assert_eq!(ok.status, "ok");
        let badge = ok.badge.expect("badge present");
        assert_eq!(badge.ticket_id, "t-1");
        assert_eq!(badge.attendee_name, "Ada Lovelace");
        assert_eq!(badge.perks, vec!["Lounge".to_string(), "Wi-Fi".to_string()]);
        assert_eq!(badge.checked_in_at, "2026-12-12T10:05:00Z");

        // Second offline scan of same pass -> already_checked_in.
        let dup = db
            .check_in_offline(event_id, "qr-1", "2026-12-12T10:06:00Z")
            .expect("duplicate offline scan");
        assert_eq!(dup.status, "already_checked_in");

        // Subsequent snapshot refresh with server still reporting qr-1 as "issued"
        // MUST preserve local pending checked_in state and prune removed pass t-2.
        let after_refresh = db
            .save_snapshot(
                event_id,
                &[sample_pass("t-1", "qr-1", "Ada Lovelace", "issued")],
            )
            .expect("refresh snapshot");
        assert_eq!(
            after_refresh,
            OfflineStats {
                cached_count: 1,
                pending_count: 1,
            }
        );

        let still_dup = db
            .check_in_offline(event_id, "qr-1", "2026-12-12T10:07:00Z")
            .expect("still duplicate after refresh");
        assert_eq!(still_dup.status, "already_checked_in");

        // List pending -> mark synced -> pending count drops to 0.
        let pending = db.list_pending_sync(event_id).expect("list pending");
        assert_eq!(pending.len(), 1);
        assert_eq!(pending[0].qr_token, "qr-1");
        assert_eq!(pending[0].checked_in_at, "2026-12-12T10:05:00Z");

        let synced_stats = db
            .mark_synced(event_id, &["qr-1".to_string()])
            .expect("mark synced");
        assert_eq!(
            synced_stats,
            OfflineStats {
                cached_count: 1,
                pending_count: 0,
            }
        );
        assert!(db.list_pending_sync(event_id).expect("empty pending").is_empty());
    }

    #[test]
    fn mark_local_checked_in_updates_cached_status() {
        let db = OfflineDb::open_in_memory().expect("open db");
        let event_id = "event-2";
        db.save_snapshot(
            event_id,
            &[sample_pass("t-10", "qr-10", "Linus Torvalds", "issued")],
        )
        .expect("save snapshot");

        db.mark_local_checked_in(event_id, "qr-10", "2026-12-12T11:00:00Z")
            .expect("mark local checked in");

        let dup = db
            .check_in_offline(event_id, "qr-10", "2026-12-12T11:01:00Z")
            .expect("duplicate after online scan");
        assert_eq!(dup.status, "already_checked_in");
        assert_eq!(
            db.get_offline_stats(event_id).expect("stats").pending_count,
            0
        );
    }
}
