# Prod-like data, part 3: fork the default session into a session, break the data with a migration, roll back.
# Recorded by prod-like.record.sh against examples/prod-like-data, v1.0 already saved in the default session.

Source "common.tape"
Output "prod-like-session.mp4"

# The waits are real; played back faster so the loop stays short.
Set PlaybackSpeed 1.5

# Taller and smaller than the rest: the rollback and the counts around it stay on one screen, the session table on
# one line a row.
Set Height 900
Set FontSize 15

Set TypingSpeed 40ms
Type "arcave down --force"
Enter
Wait+Screen /Took down/
Wait
Type "arcave session create --from=default --name=feat/search-hints"
Enter
Wait+Screen /Session feat/
Wait
Type "arcave session set feat/search-hints"
Enter
Wait
Sleep 2s

Hide
Type "clear"
Enter
Wait
Show

Type "arcave up v1.0"
Enter
Wait+Screen /Up from v1.0/
Wait
Type "arcave session list"
Enter
Wait
Sleep 4s

Hide
Type "clear"
Enter
Wait
Show

Type "arcave savepoint create before-migration"
Enter
Wait+Screen /Savepoint before-migration/
Wait
Sleep 3s

Hide
Type "clear"
Enter
Wait
Show

Type "# the migration has lost its WHERE"
Enter
Set TypingSpeed 15ms
Type "docker compose exec -T db psql -U musicbrainz < migrations/001_drop_search_hint_aliases.sql"
Enter
Wait
Type "docker compose exec db psql -U musicbrainz -c 'select count(*) as aliases from musicbrainz.artist_alias'"
Enter
Wait
Sleep 1.5s

Set TypingSpeed 40ms
Type "arcave rollback before-migration"
Enter
Wait+Screen /Rolled back to/
Wait
Set TypingSpeed 15ms
Type "docker compose exec db psql -U musicbrainz -c 'select count(*) as aliases from musicbrainz.artist_alias'"
Enter
Wait
Sleep 5s
