ALTER TABLE channels DROP CONSTRAINT channels_kind_check;
ALTER TABLE channels ADD CONSTRAINT channels_kind_check
    CHECK (kind IN ('web_widget', 'wecom', 'wecom_kf', 'feishu', 'lark', 'wechat_mp', 'webhook', 'qiyu'));
