-- 272_chat_counterparty_rls (down)
--
-- Restores the permissive policies of migration 049. This re-opens M4 for chat;
-- use it only to roll back a deploy.
BEGIN;

DROP POLICY IF EXISTS chat_conversations_select ON chat.conversations;
DROP POLICY IF EXISTS chat_conversations_insert ON chat.conversations;
DROP POLICY IF EXISTS chat_conversations_update ON chat.conversations;
DROP POLICY IF EXISTS chat_conversations_delete ON chat.conversations;
DROP POLICY IF EXISTS chat_participants_tenant  ON chat.participants;
DROP POLICY IF EXISTS chat_messages_select ON chat.messages;
DROP POLICY IF EXISTS chat_messages_insert ON chat.messages;
DROP POLICY IF EXISTS chat_messages_update ON chat.messages;
DROP POLICY IF EXISTS chat_messages_delete ON chat.messages;

CREATE POLICY chat_conversations_policy ON chat.conversations USING (true) WITH CHECK (true);
CREATE POLICY chat_participants_policy  ON chat.participants  USING (true) WITH CHECK (true);
CREATE POLICY chat_messages_policy      ON chat.messages      USING (true) WITH CHECK (true);

DROP INDEX IF EXISTS chat.conversations_counterparty_idx;
ALTER TABLE chat.conversations DROP COLUMN IF EXISTS counterparty_org_id;

COMMIT;
