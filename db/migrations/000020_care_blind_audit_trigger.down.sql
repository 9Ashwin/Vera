DELETE FROM automation_rules WHERE trigger_kind = 'care_blind_audit';

ALTER TABLE automation_rules
    DROP CONSTRAINT IF EXISTS automation_rules_trigger_kind_check;

ALTER TABLE automation_rules
    ADD CONSTRAINT automation_rules_trigger_kind_check
    CHECK (trigger_kind IN (
        'ticket_sla_warn',
        'idle_conversation_close',
        'eval_daily_regression',
        'shipping_anomaly_notify',
        'event_rule',
        'rsi_evolution_cycle'
    ));
