# Re-record: vhs docs/assets/bogie-new-controller.tape  (needs the installed
# bogie v1.1.0 and Go). Hidden setup only puts v1.1.0 first on PATH and
# shortens the prompt.
Output docs/assets/bogie-new-controller.gif
Set Shell "bash"
Set FontSize 16
Set Width 1100
Set Height 420
Set Padding 12
Set TypingSpeed 30ms
Set Framerate 12
Set Theme { "name": "demo", "background": "#272822", "foreground": "#f8f8f2", "cursor": "#f8f8f0", "black": "#272822", "red": "#f92672", "green": "#a6e22e", "yellow": "#f4bf75", "blue": "#66d9ef", "magenta": "#ae81ff", "cyan": "#a1efe4", "white": "#f8f8f2", "brightBlack": "#75715e", "brightRed": "#f92672", "brightGreen": "#a6e22e", "brightYellow": "#f4bf75", "brightBlue": "#66d9ef", "brightMagenta": "#ae81ff", "brightCyan": "#a1efe4", "brightWhite": "#f9f8f5" }

Hide
Type `unset NO_COLOR; export TERM=xterm-256color; export PS1=$'\[\e[1;32m\]$\[\e[0m\] '; export PATH=$HOME/go/bin:$PATH; cd $(mktemp -d); clear; bogie version`
Enter
Wait+Screen /v1.1.0/
Type "clear"
Enter
Show

Sleep 500ms
Type "bogie new blog"
Enter
Sleep 3s
Type "cd blog"
Enter
Type "clear"
Enter
Type "bogie g controller pages home about"
Enter
Sleep 2s
Type "go build ./..."
Enter
Sleep 4s
Sleep 1s
