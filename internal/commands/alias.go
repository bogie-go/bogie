package commands

// aliases are the short forms `s`, `t`, `g`, `d` and `c`, and only those.
var aliases = map[string]string{
	"c": "console",
	"s": "server",
	"t": "test",
	"g": "generate",
	"d": "destroy",
}

// Expand turns a short form into the command it stands for, and leaves
// anything else as it is.
func Expand(command string) string {
	if full, ok := aliases[command]; ok {
		return full
	}
	return command
}
