# An agent in a sandbox: OpenCode in a Docker Sandbox migrates the orders service, places test orders and rolls the
# environment on the host back through arcave's MCP tools. Recorded by agent-sandbox.record.sh, which also plays the
# setup and the agent's run back faster: the tape itself runs in real time.

Source "common.tape"
Output "agent-sandbox.mp4"

# Wider than the rest: OpenCode shows the session's panel, with the MCP gateway, beside the chat.
Set Width 1400
Set Height 860
Set FontSize 15
Set WaitTimeout 600s

Type "make agent"
Enter
Sleep 15s

# OpenCode starts on a free model of its own.
Set TypingSpeed 160ms
Type "/models"
Sleep 1s
Enter
Sleep 2s
Type "Sonnet 5.5"
Sleep 2s
Enter
Sleep 2s
# The model's variant: Default.
Enter
Sleep 2s

Type "Read AGENTS.md and TASK.md, tell me your plan and wait for my go."
Sleep 2s
Enter

# The plan: seconds to write, the rest of the pause to read.
Sleep 34s
Type "Go."
Sleep 1s
Enter

# The line under the agent's report carries the run's time, in minutes, once the run is over.
Wait+Screen /\dm \d+s · \d/
Sleep 8s

# What the run left behind, asked of the agent: it reads the savepoints through the same gateway.
Type "List the savepoints of orders-env, safety snapshots too."
Sleep 1s
Enter
Sleep 30s
