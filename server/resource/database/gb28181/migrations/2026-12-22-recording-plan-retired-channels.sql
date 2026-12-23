CREATE TABLE IF NOT EXISTS gb_recording_retired_channel_retention (
  channel_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
  retention_days INT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci;

-- Preserve the last plan-specific retention for historical and late-indexed files.
INSERT INTO gb_recording_retired_channel_retention (channel_id, retention_days)
SELECT b.channel_id, p.retention_days
FROM gb_recording_plan_binding b
JOIN gb_recording_plan p ON p.id = b.plan_id
WHERE p.deleted_at IS NULL AND p.retention_days > 0
  AND NOT EXISTS (SELECT 1 FROM gb_channel c WHERE c.id = b.channel_id AND c.deleted_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM gb_recording_retired_channel_retention r WHERE r.channel_id = b.channel_id);

DELETE FROM gb_recording_plan_binding
WHERE NOT EXISTS (
  SELECT 1 FROM gb_channel c WHERE c.id = gb_recording_plan_binding.channel_id AND c.deleted_at IS NULL
);

-- Keep states that still own an unfinished recording, regardless of stale scheduler leases.
DELETE FROM gb_recording_plan_channel_state
WHERE actual_state = 'idle'
  AND NOT EXISTS (
    SELECT 1 FROM gb_channel c WHERE c.id = gb_recording_plan_channel_state.channel_id AND c.deleted_at IS NULL
  )
  AND NOT EXISTS (
    SELECT 1 FROM gb_recording_session s
    WHERE s.channel_id = gb_recording_plan_channel_state.channel_id
      AND (s.state IN ('starting', 'recording', 'stopping') OR
           (s.state = 'failed' AND s.last_error LIKE '停止录像失败:%'))
  );
