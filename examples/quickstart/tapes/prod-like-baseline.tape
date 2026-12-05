# Prod-like data, part 2: an empty dev, the anonymized dump restored into it, saved as v1.0.
# Recorded by prod-like.record.sh against examples/prod-like-data: the dump taken, dev not up yet.

Source "common.tape"
Output "prod-like-baseline.mp4"

# The waits are real; played back faster so the loop stays short.
Set PlaybackSpeed 1.5

Set TypingSpeed 40ms
Type "docker compose up -d --wait"
Enter
Wait
Type "docker compose exec db psql -U musicbrainz -c '\dn'"
Enter
Wait
Sleep 2s
Type "greenmask restore latest"
Enter
Wait+Screen /restoring dump/
Wait
Set TypingSpeed 15ms
Type "docker compose exec db psql -U musicbrainz -c 'select (select count(*) from musicbrainz.artist) as artists, (select count(*) from musicbrainz.artist_alias) as aliases'"
Enter
Wait
Sleep 3s

Hide
Type "clear"
Enter
Wait
Show

Set TypingSpeed 40ms
Type "arcave init"
Enter
Wait
Type "export ARCAVE_COMPOSE_PROJECT_NAME=musicbrainz-dev"
Enter
Wait
Type "arcave savepoint create v1.0"
Enter
Wait+Screen /Savepoint v1.0/
Wait
Sleep 5s
