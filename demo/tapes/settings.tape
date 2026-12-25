# Try settings on the screen, and keep them.

Type ","
Wait+Screen /theme\.mode/
Sleep 500ms
Show
Sleep 1.5s

# theme.mode: light, and then dark
Right
Sleep 1.3s
Right
Sleep 1.3s

# theme.dark
Down
Sleep 400ms
Right
Sleep 1.2s
Right
Sleep 1.2s

# file_list.position
Down@120ms theme.dark..file_list.position
Wait+Screen /▎ +file_list\.position/
Sleep 500ms
Right
Sleep 1.3s

Type "s"
Sleep 1.2s
Escape
Sleep 2s
