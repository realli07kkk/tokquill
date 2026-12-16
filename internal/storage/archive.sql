-- 四条语句必须在同一个写事务内按顺序执行。全程绑定相同的 UTC 截止日。
INSERT INTO daily_usage (day,agent_id,event_count,
  input_sum,input_known,cache_read_sum,cache_read_known,cache_write_sum,cache_write_known,output_sum,output_known,input_total_sum,input_total_known,total_sum,total_known)
SELECT day,agent_id,count(*),
       coalesce(sum(input),0) AS input_sum, count(input) AS input_known,
       coalesce(sum(cache_read),0) AS cache_read_sum, count(cache_read) AS cache_read_known,
       coalesce(sum(cache_write),0) AS cache_write_sum, count(cache_write) AS cache_write_known,
       coalesce(sum(output),0) AS output_sum, count(output) AS output_known,
       coalesce(sum(input_total),0) AS input_total_sum, count(input_total) AS input_total_known,
       coalesce(sum(total),0) AS total_sum, count(total) AS total_known
FROM usage_events WHERE day < :cut_day
GROUP BY 1,2
ON CONFLICT(day,agent_id) DO UPDATE SET
  event_count=daily_usage.event_count+excluded.event_count,
  input_sum=daily_usage.input_sum+excluded.input_sum,
  input_known=daily_usage.input_known+excluded.input_known,
  cache_read_sum=daily_usage.cache_read_sum+excluded.cache_read_sum,
  cache_read_known=daily_usage.cache_read_known+excluded.cache_read_known,
  cache_write_sum=daily_usage.cache_write_sum+excluded.cache_write_sum,
  cache_write_known=daily_usage.cache_write_known+excluded.cache_write_known,
  output_sum=daily_usage.output_sum+excluded.output_sum,
  output_known=daily_usage.output_known+excluded.output_known,
  input_total_sum=daily_usage.input_total_sum+excluded.input_total_sum,
  input_total_known=daily_usage.input_total_known+excluded.input_total_known,
  total_sum=daily_usage.total_sum+excluded.total_sum,
  total_known=daily_usage.total_known+excluded.total_known;

INSERT INTO daily_usage_groups (day,agent_id,project_key,model,event_count,
  input_sum,input_known,cache_read_sum,cache_read_known,cache_write_sum,cache_write_known,output_sum,output_known,input_total_sum,input_total_known,total_sum,total_known)
SELECT day,agent_id,coalesce(project_key,''),coalesce(model,''),count(*),
       coalesce(sum(input),0) AS input_sum, count(input) AS input_known,
       coalesce(sum(cache_read),0) AS cache_read_sum, count(cache_read) AS cache_read_known,
       coalesce(sum(cache_write),0) AS cache_write_sum, count(cache_write) AS cache_write_known,
       coalesce(sum(output),0) AS output_sum, count(output) AS output_known,
       coalesce(sum(input_total),0) AS input_total_sum, count(input_total) AS input_total_known,
       coalesce(sum(total),0) AS total_sum, count(total) AS total_known
FROM usage_events WHERE day < :cut_day
GROUP BY 1,2,3,4
ON CONFLICT(day,agent_id,project_key,model) DO UPDATE SET
  event_count=daily_usage_groups.event_count+excluded.event_count,
  input_sum=daily_usage_groups.input_sum+excluded.input_sum,
  input_known=daily_usage_groups.input_known+excluded.input_known,
  cache_read_sum=daily_usage_groups.cache_read_sum+excluded.cache_read_sum,
  cache_read_known=daily_usage_groups.cache_read_known+excluded.cache_read_known,
  cache_write_sum=daily_usage_groups.cache_write_sum+excluded.cache_write_sum,
  cache_write_known=daily_usage_groups.cache_write_known+excluded.cache_write_known,
  output_sum=daily_usage_groups.output_sum+excluded.output_sum,
  output_known=daily_usage_groups.output_known+excluded.output_known,
  input_total_sum=daily_usage_groups.input_total_sum+excluded.input_total_sum,
  input_total_known=daily_usage_groups.input_total_known+excluded.input_total_known,
  total_sum=daily_usage_groups.total_sum+excluded.total_sum,
  total_known=daily_usage_groups.total_known+excluded.total_known;

UPDATE event_ids SET purged_ms=:now_ms
WHERE (agent_id,event_key) IN (SELECT agent_id,event_key FROM usage_events WHERE day < :cut_day);
DELETE FROM usage_events WHERE day < :cut_day;
