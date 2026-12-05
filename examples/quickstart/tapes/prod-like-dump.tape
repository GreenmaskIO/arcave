# Prod-like data, part 1: the source database, what the transformers do to it, the anonymized dump of the subset.
# Recorded by prod-like.record.sh against examples/prod-like-data, nothing up, images pulled and built.

Source "common.tape"
Output "prod-like-dump.mp4"

# Smaller than the rest: Greenmask's tables are wide.
Set FontSize 13

# The waits are real; played back faster so the loop stays short.
Set PlaybackSpeed 1.6

Set TypingSpeed 40ms
Type "docker compose up -d --wait"
Enter
Wait
Set TypingSpeed 15ms
Type "docker compose exec db psql -U musicbrainz -d musicbrainz_db -c 'select count(*) as artists from musicbrainz.artist'"
Enter
Wait
Sleep 3s

Hide
Type "clear"
Enter
Wait
Show

Type "greenmask validate --data --diff --transformed-only --table musicbrainz.editor --rows-limit 3 --table-format horizontal"
Enter
Wait
Sleep 7s

Hide
Type "clear"
Enter
Wait
Show

Set TypingSpeed 40ms
Type "greenmask dump"
Enter
Wait
Type "greenmask list-dumps"
Enter
Wait+Screen /COMPRESSED SIZE/
Wait
Sleep 6s
