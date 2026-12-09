use std::fs;
use std::path::PathBuf;

const BADGES_SUBDIR: &str = "xhibia-badges";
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

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![save_badge_pdf])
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
