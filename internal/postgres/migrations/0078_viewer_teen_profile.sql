-- "Unge" (teen) becomes a first-class viewer profile beside "main" (Voksen)
-- and "kids" (Børn). Both teen and kids open the kids addon; a kids viewer's
-- own address always leaves out the teen section, a teen viewer's never does.
ALTER TABLE streaming_viewers DROP CONSTRAINT streaming_viewers_profile_check;
ALTER TABLE streaming_viewers
    ADD CONSTRAINT streaming_viewers_profile_check CHECK (profile IN ('main', 'teen', 'kids'));

-- Until now a kids viewer's own address included the teen section unless the
-- "uden-unge" address was installed. Keep exactly that: existing kids viewers
-- become teen, and the owner moves the youngest to kids (Børn) afterwards.
UPDATE streaming_viewers SET profile = 'teen' WHERE profile = 'kids';
