-- 272_chat_counterparty_rls (up)
--
-- Audit M7 and the chat part of M4.
--
-- M7: a conversation stored only the organization that started it, so the
-- supplier a pharmacy wrote to never saw the thread and could not answer it.
-- chat.conversations gains counterparty_org_id, the other organization.
-- Existing conversations keep it NULL: the live schema never recorded who they
-- were addressed to, so they stay visible to their creator only.
--
-- M4: migration 049 left USING (true) policies on the three chat tables, which
-- void tenant isolation (permissive policies are OR-ed). They are replaced by
-- policies that name the two organizations of a thread. Every chat query runs
-- through db.InTx / db.InReadTx under the caller's tenant (internal/modules/
-- chat/postgres), so a policy that follows organization_id and
-- counterparty_org_id sees exactly what those queries already filter on.
BEGIN;

ALTER TABLE chat.conversations
    ADD COLUMN IF NOT EXISTS counterparty_org_id BIGINT REFERENCES org.organizations(id) ON DELETE SET NULL;

COMMENT ON COLUMN chat.conversations.counterparty_org_id IS
    'المنظمة الطرف الآخر في المحادثة (المورد عند مراسلة صيدلية له)؛ تقرأ المحادثة وترد عليها';

CREATE INDEX IF NOT EXISTS conversations_counterparty_idx
    ON chat.conversations (counterparty_org_id) WHERE deleted_at IS NULL;

ALTER TABLE chat.conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat.participants  ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat.messages      ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat.conversations FORCE ROW LEVEL SECURITY;
ALTER TABLE chat.participants  FORCE ROW LEVEL SECURITY;
ALTER TABLE chat.messages      FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS chat_conversations_policy ON chat.conversations;
DROP POLICY IF EXISTS chat_participants_policy  ON chat.participants;
DROP POLICY IF EXISTS chat_messages_policy      ON chat.messages;

-- Conversations: both organizations read and touch the thread; only the
-- organization that starts it may create it.
CREATE POLICY chat_conversations_select ON chat.conversations FOR SELECT
    USING (platform.tenant_visible(organization_id) OR platform.tenant_visible(counterparty_org_id));
CREATE POLICY chat_conversations_insert ON chat.conversations FOR INSERT
    WITH CHECK (platform.tenant_visible(organization_id));
CREATE POLICY chat_conversations_update ON chat.conversations FOR UPDATE
    USING (platform.tenant_visible(organization_id) OR platform.tenant_visible(counterparty_org_id))
    WITH CHECK (platform.tenant_visible(organization_id) OR platform.tenant_visible(counterparty_org_id));
CREATE POLICY chat_conversations_delete ON chat.conversations FOR DELETE
    USING (platform.tenant_visible(organization_id));

-- Participants: an organization sees and writes its own participant rows (read
-- state per user); it never reads the other side's.
CREATE POLICY chat_participants_tenant ON chat.participants
    USING (platform.tenant_visible(organization_id))
    WITH CHECK (platform.tenant_visible(organization_id));

-- Messages follow the conversation: visible when the conversation is visible
-- (the subquery is itself filtered by the conversation policy above). A message
-- is written by one of the two organizations, as itself.
CREATE POLICY chat_messages_select ON chat.messages FOR SELECT
    USING (EXISTS (SELECT 1 FROM chat.conversations c WHERE c.id = chat.messages.conversation_id));
CREATE POLICY chat_messages_insert ON chat.messages FOR INSERT
    WITH CHECK (platform.tenant_visible(sender_org_id)
                AND EXISTS (SELECT 1 FROM chat.conversations c WHERE c.id = chat.messages.conversation_id));
CREATE POLICY chat_messages_update ON chat.messages FOR UPDATE
    USING (platform.tenant_visible(sender_org_id))
    WITH CHECK (platform.tenant_visible(sender_org_id));
CREATE POLICY chat_messages_delete ON chat.messages FOR DELETE
    USING (platform.tenant_visible(sender_org_id));

COMMIT;
