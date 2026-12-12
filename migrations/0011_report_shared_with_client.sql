-- 團隊開的單可以分享給客戶：1 時客戶的清單、看板、編號與附圖都看得到這張單。既有資料維持 0。
ALTER TABLE reports ADD COLUMN shared_with_client INTEGER NOT NULL DEFAULT 0;

-- Assignment and read markers do not change source input or transfer control.
CREATE TRIGGER reports_revision_update AFTER UPDATE ON reports
WHEN NEW.title IS NOT OLD.title
    OR NEW.description IS NOT OLD.description
    OR NEW.category IS NOT OLD.category
    OR NEW.page_url IS NOT OLD.page_url
    OR NEW.reporter_name IS NOT OLD.reporter_name
    OR NEW.status IS NOT OLD.status
    OR NEW.completed_at IS NOT OLD.completed_at
    OR NEW.client_deleted_at IS NOT OLD.client_deleted_at
    OR NEW.shared_with_client IS NOT OLD.shared_with_client
    OR NEW.creator_type IS NOT OLD.creator_type
    OR NEW.project_id IS NOT OLD.project_id
    OR NEW.adjustment_note IS NOT OLD.adjustment_note
    OR NEW.manual_takeover IS NOT OLD.manual_takeover
BEGIN
    UPDATE reports SET report_revision = report_revision + 1 WHERE id = NEW.id;
END;
