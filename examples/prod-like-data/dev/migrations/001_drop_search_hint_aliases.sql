-- Search hints (alias type 3) move to the new search index: drop them from artist_alias.
DELETE FROM musicbrainz.artist_alias;
