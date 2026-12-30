# Try settings while the text stays in sight, and save them. LOOK and REST are
# how far the theme for the background of the recording is from its neighbors.

Type ","
Wait+Screen /underline_style/
Sleep 500ms
Show
Sleep 1.5s

# theme.dark or theme.light
Down@150ms LOOK
Sleep 600ms
Right
Sleep 1.5s
Right
Sleep 1.5s

# text.headings
Down@150ms REST
Sleep 600ms
Right
Sleep 1.5s

Type "s"
Sleep 1.5s
Escape
Sleep 2s
