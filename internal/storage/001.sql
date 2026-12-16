-- 由宿主开启 IMMEDIATE 事务并复核 application_id、user_version 和库来源后执行。
-- 0x54513031 = TQ01。仅用于全新 TokQuill 数据库。
PRAGMA application_id=0x54513031;
CREATE TABLE agents (
  agent_id TEXT PRIMARY KEY, origin TEXT NOT NULL CHECK(origin IN ('builtin','custom')),
  identity_version INTEGER NOT NULL CHECK(identity_version>0)
) STRICT, WITHOUT ROWID;
-- 每个获准目录只保留最近一次扫描状态，供重启与独立 CLI 共用，不保存路径或原始异常。
CREATE TABLE scan_status (
  agent_id TEXT NOT NULL REFERENCES agents(agent_id), root_id TEXT NOT NULL,
  started_ms INTEGER NOT NULL, finished_ms INTEGER, last_success_ms INTEGER,
  result TEXT NOT NULL CHECK(result IN ('running','success','partial','failed','cancelled','interrupted')),
  issue_code TEXT CHECK(length(issue_code) BETWEEN 1 AND 48 AND issue_code NOT GLOB '*[^A-Z0-9_]*'),
  inserted_count INTEGER NOT NULL DEFAULT 0 CHECK(inserted_count>=0),
  duplicate_count INTEGER NOT NULL DEFAULT 0 CHECK(duplicate_count>=0),
  skipped_count INTEGER NOT NULL DEFAULT 0 CHECK(skipped_count>=0),
  PRIMARY KEY(agent_id,root_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE source_checkpoints (
  agent_id TEXT NOT NULL REFERENCES agents(agent_id), root_id TEXT NOT NULL,
  source_key TEXT NOT NULL, generation TEXT NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('usage','latency')),
  state_version INTEGER NOT NULL CHECK(state_version>0),
  rev INTEGER NOT NULL CHECK(rev>0), position INTEGER NOT NULL CHECK(position>0),
  state_json TEXT NOT NULL CHECK(json_valid(state_json) AND json_type(state_json)='array'),
  updated_ms INTEGER NOT NULL,
  PRIMARY KEY(agent_id,root_id,source_key,generation)
) STRICT, WITHOUT ROWID;

-- 保留身份和不可变事实指纹。purged_ms 非空时即为永久墓碑。
CREATE TABLE event_ids (
  agent_id TEXT NOT NULL REFERENCES agents(agent_id), event_key TEXT NOT NULL,
  link_key TEXT, fact_hash TEXT NOT NULL, purged_ms INTEGER,
  PRIMARY KEY(agent_id,event_key), UNIQUE(agent_id,link_key)
) STRICT, WITHOUT ROWID;
CREATE VIEW purged_usage_events AS
  SELECT agent_id,event_key,link_key,fact_hash,purged_ms FROM event_ids WHERE purged_ms IS NOT NULL;

CREATE TABLE usage_events (
  agent_id TEXT NOT NULL, event_key TEXT NOT NULL, at_ms INTEGER NOT NULL CHECK(at_ms BETWEEN 0 AND 253402300799999),
  day INTEGER GENERATED ALWAYS AS (at_ms / 86400000) STORED,
  project_key TEXT CHECK(project_key<>''), model TEXT CHECK(model<>''),
  input INTEGER CHECK(input>=0), cache_read INTEGER CHECK(cache_read>=0),
  cache_write INTEGER CHECK(cache_write>=0), output INTEGER CHECK(output>=0),
  input_total INTEGER CHECK(input_total>=0),
  total INTEGER GENERATED ALWAYS AS (input_total + output) STORED,
  latency_ms INTEGER CHECK(latency_ms>=0),
  PRIMARY KEY(agent_id,event_key),
  FOREIGN KEY(agent_id,event_key) REFERENCES event_ids(agent_id,event_key),
  CHECK(input_total IS NULL OR input_total >= coalesce(input,0)+coalesce(cache_read,0)+coalesce(cache_write,0)),
  CHECK(input IS NULL OR cache_read IS NULL OR cache_write IS NULL OR
    (input_total IS NOT NULL AND input_total=input+cache_read+cache_write))
) STRICT, WITHOUT ROWID;
CREATE INDEX events_recent ON usage_events(at_ms DESC,agent_id,event_key);
CREATE INDEX events_agent ON usage_events(agent_id,at_ms DESC,event_key);
CREATE INDEX events_day ON usage_events(day,agent_id);
CREATE TRIGGER refuse_purged BEFORE INSERT ON usage_events
WHEN EXISTS (SELECT 1 FROM event_ids i WHERE i.agent_id=NEW.agent_id AND i.event_key=NEW.event_key AND i.purged_ms IS NOT NULL)
BEGIN SELECT RAISE(ABORT,'PURGED_EVENT'); END;

-- 仅保存未匹配的延迟。匹配后在同一事务内删除。
CREATE TABLE latency_bindings (
  agent_id TEXT NOT NULL REFERENCES agents(agent_id), link_key TEXT NOT NULL,
  latency_ms INTEGER NOT NULL CHECK(latency_ms>=0), first_seen_ms INTEGER NOT NULL,
  PRIMARY KEY(agent_id,link_key)
) STRICT, WITHOUT ROWID;

CREATE TABLE daily_usage (
  day INTEGER NOT NULL, agent_id TEXT NOT NULL,
  event_count INTEGER NOT NULL CHECK(event_count>0),
  input_sum INTEGER NOT NULL CHECK(input_sum>=0), input_known INTEGER NOT NULL CHECK(input_known BETWEEN 0 AND event_count),
  cache_read_sum INTEGER NOT NULL CHECK(cache_read_sum>=0), cache_read_known INTEGER NOT NULL CHECK(cache_read_known BETWEEN 0 AND event_count),
  cache_write_sum INTEGER NOT NULL CHECK(cache_write_sum>=0), cache_write_known INTEGER NOT NULL CHECK(cache_write_known BETWEEN 0 AND event_count),
  output_sum INTEGER NOT NULL CHECK(output_sum>=0), output_known INTEGER NOT NULL CHECK(output_known BETWEEN 0 AND event_count),
  input_total_sum INTEGER NOT NULL CHECK(input_total_sum>=0), input_total_known INTEGER NOT NULL CHECK(input_total_known BETWEEN 0 AND event_count),
  total_sum INTEGER NOT NULL CHECK(total_sum>=0), total_known INTEGER NOT NULL CHECK(total_known BETWEEN 0 AND event_count),
  PRIMARY KEY(day,agent_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE daily_usage_groups (
  day INTEGER NOT NULL, agent_id TEXT NOT NULL,
  project_key TEXT NOT NULL, model TEXT NOT NULL,
  event_count INTEGER NOT NULL CHECK(event_count>0),
  input_sum INTEGER NOT NULL CHECK(input_sum>=0), input_known INTEGER NOT NULL CHECK(input_known BETWEEN 0 AND event_count),
  cache_read_sum INTEGER NOT NULL CHECK(cache_read_sum>=0), cache_read_known INTEGER NOT NULL CHECK(cache_read_known BETWEEN 0 AND event_count),
  cache_write_sum INTEGER NOT NULL CHECK(cache_write_sum>=0), cache_write_known INTEGER NOT NULL CHECK(cache_write_known BETWEEN 0 AND event_count),
  output_sum INTEGER NOT NULL CHECK(output_sum>=0), output_known INTEGER NOT NULL CHECK(output_known BETWEEN 0 AND event_count),
  input_total_sum INTEGER NOT NULL CHECK(input_total_sum>=0), input_total_known INTEGER NOT NULL CHECK(input_total_known BETWEEN 0 AND event_count),
  total_sum INTEGER NOT NULL CHECK(total_sum>=0), total_known INTEGER NOT NULL CHECK(total_known BETWEEN 0 AND event_count),
  PRIMARY KEY(day,agent_id,project_key,model)
) STRICT, WITHOUT ROWID;
CREATE INDEX daily_by_agent ON daily_usage(agent_id,day);
CREATE INDEX groups_by_agent ON daily_usage_groups(agent_id,day);
CREATE TABLE cleanup (id INTEGER PRIMARY KEY CHECK(id=1), at_ms INTEGER NOT NULL, archived INTEGER NOT NULL, expired INTEGER NOT NULL) STRICT;
PRAGMA user_version=1;
