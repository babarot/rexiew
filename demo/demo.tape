# The demo of the README: look through what an agent changed, comment on a line,
# send the comment, and see what the agent did about it.
#
# Run it with: mise run demo

Output demo.gif

Set Shell "bash"
Set FontSize 16
Set Width 1200
Set Height 700
Set Padding 12
Set Framerate 15
Set TypingSpeed 55ms
Set Theme "Catppuccin Mocha"

Hide
Type "exec ./start bash --noprofile --norc"
Enter
Sleep 1s
Type "clear"
Enter
Sleep 500ms
Show

Type "rexiew"
Enter
Sleep 2.5s

# The changes of a file, one after the other
Type "]"
Sleep 1.1s
Type "]"
Sleep 1.1s
Type "]"
Sleep 1.1s
Type "j"
Sleep 1.2s

# A comment on the line
Type "c"
Sleep 600ms
Type "A coupon over the total makes this negative. It should not pay out."
Sleep 1s
Enter
Sleep 1.5s

# It goes to the agent, which works for some seconds
Type "s"
Sleep 7.5s

# What the agent changed in that turn
Shift+Tab
Sleep 1s
Shift+Tab
Sleep 3.5s

# rexiew ends by itself, and with it all that it runs
Hide
Type "q"
Sleep 1s
