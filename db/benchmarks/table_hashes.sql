-- Only for the small, synthetic restore drill. Sorted canonical JSON gives a
-- stable fingerprint irrespective of physical row order after pg_restore.
SET timezone = 'UTC';
SELECT format(
  'SELECT %L,count(*),encode(sha256(convert_to(coalesce(string_agg(to_jsonb(t)::text, E''\n'' ORDER BY to_jsonb(t)::text),''''),''UTF8'')),''hex'') FROM public.%I t',
  tablename,tablename)
FROM pg_tables WHERE schemaname='public' ORDER BY tablename
\gexec
