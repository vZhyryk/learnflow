-- Validates the NOT VALID constraints of 000027.
ALTER TABLE notifications
    VALIDATE CONSTRAINT notifications_kind_check;

ALTER TABLE admin_actions
    VALIDATE CONSTRAINT admin_actions_action_type_check;
