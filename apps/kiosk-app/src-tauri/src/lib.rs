mod offline_db;

use offline_db::{
    OfflineCheckinResult, OfflineDb, OfflineStats, PendingCheckinRecord, SnapshotPass,
};
use std::fs;
use std::path::PathBuf;
use tauri::{Manager, State};

const BADGES_SUBDIR: &str = "xhibia-badges";
const OFFLINE_DB_FILENAME: &str = "kiosk_offline.db";
const MAX_PDF_BYTES: usize = 10 * 1024 * 1024;

fn sanitize_filename(raw: &str) -> String {
    let base_name = raw.rsplit(['/', '\\']).next().unwrap_or("");
    let cleaned: String = base_name
        .chars()
        .filter(|ch| ch.is_ascii_alphanumeric() || matches!(ch, '.' | '-' | '_'))
        .collect();
    let trimmed = cleaned.trim_start_matches('.');

    if trimmed.is_empty() {
        return "visitor-badge.pdf".to_string();
    }

    if trimmed.to_ascii_lowercase().ends_with(".pdf") {
        trimmed.to_string()
    } else {
        format!("{trimmed}.pdf")
    }
}

fn badges_directory() -> PathBuf {
    std::env::temp_dir().join(BADGES_SUBDIR)
}

#[tauri::command]
fn save_badge_pdf(filename: String, pdf_bytes: Vec<u8>) -> Result<String, String> {
    if pdf_bytes.is_empty() {
        return Err("Badge PDF payload is empty.".to_string());
    }

    if pdf_bytes.len() > MAX_PDF_BYTES {
        return Err("Badge PDF payload exceeds 10 MB limit.".to_string());
    }

    if !pdf_bytes.starts_with(b"%PDF-") {
        return Err("Payload is not a valid PDF document.".to_string());
    }

    let safe_filename = sanitize_filename(&filename);
    let target_dir = badges_directory();
    fs::create_dir_all(&target_dir)
        .map_err(|err| format!("Failed to prepare badge spool directory: {err}"))?;

    let target_path = target_dir.join(safe_filename);
    fs::write(&target_path, &pdf_bytes)
        .map_err(|err| format!("Failed to write badge PDF to spool directory: {err}"))?;

    Ok(target_path.to_string_lossy().into_owned())
}

#[tauri::command]
fn kiosk_save_snapshot(
    state: State<'_, OfflineDb>,
    event_id: String,
    passes: Vec<SnapshotPass>,
) -> Result<OfflineStats, String> {
    state.save_snapshot(&event_id, &passes)
}

#[tauri::command]
fn kiosk_check_in_offline(
    state: State<'_, OfflineDb>,
    event_id: String,
    qr_token: String,
    checked_in_at: String,
) -> Result<OfflineCheckinResult, String> {
    state.check_in_offline(&event_id, &qr_token, &checked_in_at)
}

#[tauri::command]
fn kiosk_mark_local_checked_in(
    state: State<'_, OfflineDb>,
    event_id: String,
    qr_token: String,
    checked_in_at: String,
) -> Result<(), String> {
    state.mark_local_checked_in(&event_id, &qr_token, &checked_in_at)
}

#[tauri::command]
fn kiosk_list_pending_sync(
    state: State<'_, OfflineDb>,
    event_id: String,
) -> Result<Vec<PendingCheckinRecord>, String> {
    state.list_pending_sync(&event_id)
}

#[tauri::command]
fn kiosk_mark_synced(
    state: State<'_, OfflineDb>,
    event_id: String,
    qr_tokens: Vec<String>,
) -> Result<OfflineStats, String> {
    state.mark_synced(&event_id, &qr_tokens)
}

#[tauri::command]
fn kiosk_get_offline_stats(
    state: State<'_, OfflineDb>,
    event_id: String,
) -> Result<OfflineStats, String> {
    state.get_offline_stats(&event_id)
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .setup(|app| {
            let db_dir = app
                .path()
                .app_data_dir()
                .unwrap_or_else(|_| std::env::temp_dir().join("xhibia-kiosk"));
            let db_path = db_dir.join(OFFLINE_DB_FILENAME);
            let db = OfflineDb::open(&db_path).map_err(std::io::Error::other)?;
            app.manage(db);
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            save_badge_pdf,
            kiosk_save_snapshot,
            kiosk_check_in_offline,
            kiosk_mark_local_checked_in,
            kiosk_list_pending_sync,
            kiosk_mark_synced,
            kiosk_get_offline_stats,
        ])
        .run(tauri::generate_context!())
        .expect("error while running Xhibia Kiosk application");
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sanitizes_traversal_and_enforces_pdf_extension() {
        assert_eq!(sanitize_filename("../../evil/badge-01"), "badge-01.pdf");
        assert_eq!(sanitize_filename("..hidden"), "hidden.pdf");
        assert_eq!(sanitize_filename("visitor_123.pdf"), "visitor_123.pdf");
        assert_eq!(sanitize_filename("///"), "visitor-badge.pdf");
    }

    #[test]
    fn saves_valid_pdf_to_temp_badges_directory() {
        let payload = b"%PDF-1.4\n%xhibia-test\n".to_vec();
        let saved_path = save_badge_pdf("test-badge.pdf".to_string(), payload.clone())
            .expect("should save valid pdf");

        let path = PathBuf::from(&saved_path);
        assert!(path.exists());
        assert_eq!(fs::read(&path).expect("should read saved pdf"), payload);
        let _ = fs::remove_file(path);
    }

    #[test]
    fn rejects_non_pdf_payload() {
        let err = save_badge_pdf("bad.pdf".to_string(), b"not-a-pdf".to_vec())
            .expect_err("should reject invalid pdf");
        assert!(err.contains("valid PDF"));
    }
}
