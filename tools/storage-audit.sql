-- Use sqlite3 -readonly /path/to/offline-copy.db < tools/storage-audit.sql
-- This is a full scan. Never run it against a writer's live database.
PRAGMA query_only=ON;
SELECT sqlite_version() AS sqlite_version, page_size, page_count, freelist_count,
       page_size*freelist_count AS reusable_bytes, auto_vacuum
FROM pragma_page_size(),pragma_page_count(),pragma_freelist_count(),pragma_auto_vacuum();
SELECT 'dns_queries' AS history,count(*) AS records,min(timestamp) AS oldest,max(timestamp) AS newest,
       sum(length(CAST(decision_metadata AS blob))) AS metadata_bytes,
       sum(length(CAST(decision_reason AS blob))) AS reason_bytes
FROM dns_queries
UNION ALL SELECT 'events',count(*),min(timestamp),max(timestamp),sum(length(CAST(metadata AS blob))),NULL FROM events;
SELECT date(timestamp) AS day,count(*) AS requests FROM dns_queries
WHERE timestamp>=date('now','-14 days') GROUP BY date(timestamp) ORDER BY day DESC;
WITH recent AS (SELECT domain,client_ip,query_type,source FROM dns_queries ORDER BY id DESC LIMIT 100000)
SELECT count(*) AS sample,count(DISTINCT domain) AS domains,count(DISTINCT client_ip) AS addresses,
       count(DISTINCT query_type) AS types,count(DISTINCT source) AS sources FROM recent;
SELECT key,value FROM settings WHERE key IN ('retention_days','storage_policy','last_retention_pruned_at','last_retention_queries_deleted','last_retention_events_deleted');
-- Requires SQLite compiled with SQLITE_ENABLE_DBSTAT_VTAB. Includes internal fragmentation.
SELECT s.type,s.tbl_name,d.name,d.pgsize AS allocated_bytes,d.payload,d.unused
FROM dbstat('main',1) AS d LEFT JOIN sqlite_schema AS s ON d.name=s.name
ORDER BY d.pgsize DESC;
