package commands

// aliases are the short forms `s`, `t`, `g`, `d`, `c` and `r`, and only those.
var aliases = map[string]string{
	"c": "console",
	"s": "server",
	"t": "test",
	"g": "generate",
	"d": "destroy",
	"r": "recipe",
}

// Expand turns a short form into the command it stands for, and leaves
// anything else as it is.
func Expand(command string) string {
	if full, ok := aliases[command]; ok {
		return full
	}
	return command
}
