# Re-record: vhs docs/assets/bogie-demo.tape  (needs the installed bogie v1.1.0,
# docker, and a free port 8080). Hidden setup only puts v1.1.0 first on PATH,
# shortens the prompt, and moves Postgres off a port that may already be taken.
Output docs/assets/bogie-demo.gif
Set Shell "bash"
Set FontSize 16
Set Width 1100
Set Height 740
Set Padding 12
Set TypingSpeed 25ms
Set Framerate 12
Set Theme { "name": "demo", "background": "#272822", "foreground": "#f8f8f2", "cursor": "#f8f8f0", "black": "#272822", "red": "#f92672", "green": "#a6e22e", "yellow": "#f4bf75", "blue": "#66d9ef", "magenta": "#ae81ff", "cyan": "#a1efe4", "white": "#f8f8f2", "brightBlack": "#75715e", "brightRed": "#f92672", "brightGreen": "#a6e22e", "brightYellow": "#f4bf75", "brightBlue": "#66d9ef", "brightMagenta": "#ae81ff", "brightCyan": "#a1efe4", "brightWhite": "#f9f8f5" }

Hide
Type `unset NO_COLOR; export TERM=xterm-256color; export PS1=$'\[\e[1;32m\]$\[\e[0m\] '; export PATH=$HOME/go/bin:$PATH; cd $(mktemp -d); export DATABASE_URL='postgres://postgres:postgres@localhost:5441/demoapp_development?sslmode=disable'; printf 'services:\n  db:\n    ports: !override\n      - "5441:5432"\n' > /tmp/demo-compose.yml; export COMPOSE_FILE=docker-compose.yml:/tmp/demo-compose.yml; clear; bogie version`
Enter
Wait+Screen /v1.1.0/
Type "clear"
Enter
Show

Sleep 500ms
Type "bogie new demoapp"
Enter
Sleep 3s
Type "cd demoapp"
Enter
Type "clear"
Enter
Type "make up"
Enter
Sleep 4s
Type "bogie g scaffold post title:string body:text"
Enter
Sleep 4s
Type "bogie db:prepare"
Enter
Sleep 3s
Hide
Type "clear; bogie s > /tmp/demoapp.log 2>&1 & until curl -sf localhost:8080/healthz >/dev/null; do sleep 1; done; clear; echo REA''DY"
Enter
Wait+Screen@120s /^READY/
Type "clear"
Enter
Show
Type `curl -s -X POST localhost:8080/posts -H 'content-type: application/json' -d '{"title":"Hello","body":"from Go"}'`
Enter
Sleep 2s
Type "curl -s localhost:8080/posts"
Enter
Sleep 3s
Type "clear"
Enter
Type "bogie c"
Enter
Wait+Screen@120s /\(dev\):001>/
Sleep 800ms
Type "s.ListPosts(ctx, 20)"
Enter
Sleep 3s
Type "exit"
Enter
Sleep 1s
Hide
Type `clear; bogie g script titles >/dev/null; export SERVER_LOG_LEVEL=warn; printf '//go:build ignore\n\npackage main\n\nfunc run() error {\n\tposts, err := s.ListPosts(ctx, 20)\n\tif err != nil {\n\t\treturn err\n\t}\n\tfor _, p := range posts {\n\t\tfmt.Println(p.Title)\n\t}\n\treturn nil\n}\n' > script/titles.go; clear`
Enter
Sleep 2s
Show
Type "bogie runner script/titles.go"
Enter
Sleep 5s
