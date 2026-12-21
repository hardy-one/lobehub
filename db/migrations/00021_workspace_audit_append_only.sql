-- +goose Up

-- Keep public.workspace_audit_logs append-only at the database layer without
-- changing its frozen columns. Direct UPDATE and DELETE statements are
-- rejected. A DELETE caused by the baseline workspaces ON DELETE CASCADE is
-- still allowed because the parent workspace row is already gone when the
-- referential-action trigger runs.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.workspace_audit_logs_append_only()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    RAISE EXCEPTION 'workspace_audit_logs is append-only'
      USING ERRCODE = '55000';
  END IF;

  IF TG_OP = 'DELETE' AND EXISTS (
    SELECT 1 FROM public.workspaces w WHERE w.id = OLD.workspace_id
  ) THEN
    RAISE EXCEPTION 'workspace_audit_logs is append-only'
      USING ERRCODE = '55000';
  END IF;

  RETURN OLD;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS workspace_audit_logs_append_only ON public.workspace_audit_logs;
CREATE TRIGGER workspace_audit_logs_append_only
BEFORE UPDATE OR DELETE ON public.workspace_audit_logs
FOR EACH ROW EXECUTE FUNCTION public.workspace_audit_logs_append_only();
