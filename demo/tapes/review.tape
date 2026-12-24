# The demo at the top of the README: look through what an agent changed, comment on a
# line, send the comment, and see what the agent did about it.

Show
Sleep 1.5s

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
