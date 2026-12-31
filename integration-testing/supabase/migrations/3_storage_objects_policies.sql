-- Policies on storage.objects for the storage module's integration tests.
-- The storage service creates the table with Row Level Security enabled and
-- no policy, so only the secret key, whose role bypasses it, may write a file
-- until the project adds one. These let a signed-in user write, read back and
-- overwrite files under a folder named for their id in the public posters
-- bucket, and nothing else, so an upload outside that folder and an upload by
-- the anon role are refused. posters is public, so the service serves its
-- files to anyone who names them, which is how the tests read back what a
-- user uploaded. Upsert and update need the select and update policies as
-- well as insert.
create policy "users write their own folder in posters" on storage.objects
    for insert to authenticated
    with check (bucket_id = 'posters' and (storage.foldername(name))[1] = (select auth.uid()::text));
create policy "users read their own folder in posters" on storage.objects
    for select to authenticated
    using (bucket_id = 'posters' and (storage.foldername(name))[1] = (select auth.uid()::text));
create policy "users overwrite their own folder in posters" on storage.objects
    for update to authenticated
    using (bucket_id = 'posters' and (storage.foldername(name))[1] = (select auth.uid()::text))
    with check (bucket_id = 'posters' and (storage.foldername(name))[1] = (select auth.uid()::text));
