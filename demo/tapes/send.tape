# Comment on two places, send both at once, and see them in the input of the agent.

# Several lines at once
Type "]"
Sleep 300ms
Type "v"
Sleep 300ms
Type@100ms "jjj"
Sleep 500ms
Show
Sleep 1.3s
Type "c"
Sleep 400ms
Type "What if two coupons are used?"
Sleep 600ms
Enter
Sleep 1s

Type "]"
Sleep 700ms
Type "c"
Sleep 400ms
Type "Test this with two mugs."
Sleep 500ms
Enter
Sleep 1.2s

# Both go to the agent, and Rex shows its pane
Type "s"
Sleep 1.2s
Hide
Type "q"
Sleep 500ms
Type "agent"
Enter
Sleep 700ms
Show
Sleep 4s
