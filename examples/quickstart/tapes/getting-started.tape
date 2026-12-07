# Getting started, start to finish: the compose file, up, some data, init, a savepoint, a dropped table, a rollback.
# Recorded by getting-started.record.sh against examples/getting-started: nothing up, nothing initialised.

Source "common.tape"
Output "getting-started.mp4"

# The waits are real; played back faster so the video stays short.
Set PlaybackSpeed 1.5

Set TypingSpeed 40ms
Type "cat compose.yaml"
Enter
Wait
Sleep 5s
Type "docker compose up -d --wait"
Enter
Wait+Screen /Healthy/
Wait
Sleep 1s

Hide
Type "clear"
Enter
Wait
Show

Set TypingSpeed 12ms
Type `docker compose exec postgres psql -U postgres demo -c "create table notes as select g as id, 'note ' || g as text from generate_series(1, 5) g"`
Enter
Wait+Screen /SELECT 5/
Wait
Type "docker compose exec postgres psql -U postgres demo -c 'select * from notes'"
Enter
Wait+Screen /5 rows/
Wait
Sleep 2s

Hide
Type "clear"
Enter
Wait
Show

Set TypingSpeed 40ms
Type "arcave init"
Enter
Wait
Type "export ARCAVE_COMPOSE_PROJECT_NAME=myapp"
Enter
Wait
Type "arcave savepoint create before-migration"
Enter
Wait+Screen /roll back:/
Wait
Sleep 5s

Hide
Type "clear"
Enter
Wait
Show

Type "# a migration goes wrong"
Enter
Set TypingSpeed 12ms
Type "docker compose exec postgres psql -U postgres demo -c 'drop table notes'"
Enter
Wait+Screen /DROP TABLE/
Wait
Type "docker compose exec postgres psql -U postgres demo -c 'select * from notes'"
Enter
Wait+Screen /does not exist/
Wait
Sleep 1.5s

Set TypingSpeed 40ms
Type "arcave rollback before-migration"
Enter
Wait+Screen /Rolled back to/
Wait
Sleep 5s

Hide
Type "clear"
Enter
Wait
Show

Set TypingSpeed 12ms
Type "docker compose exec postgres psql -U postgres demo -c 'select * from notes'"
Enter
Wait+Screen /5 rows/
Wait
Sleep 4s
