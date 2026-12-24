-- Databases that applied 000018/000019 before they were fixed lack 'content_item' and 'expense' from 000014.
-- Only widens the CHECK, so existing rows satisfy it and NOT VALID is not needed.
ALTER TABLE admin_actions
    DROP CONSTRAINT admin_actions_target_type_check,
    ADD CONSTRAINT admin_actions_target_type_check CHECK (target_type IN ('user', 'booking', 'brief', 'course', 'failed_job', 'payment', 'support_chat', 'review', 'announcement', 'article', 'gift_coupon', 'content_item', 'expense', 'consultation_slot'));
