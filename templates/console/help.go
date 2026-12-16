package console

import (
	"strings"
	"unicode"
)

// Entity is the model name inside a store method name: "Post" for GetPost,
// "" when the method is not Get<Name> (or there is no method).
func Entity(get string) string {
	return strings.TrimPrefix(get, "Get")
}

// Help is what the word help prints. app is the app's name; get and list are
// the names of a Get and a List method found on the store ("GetPost",
// "ListPosts"), so the examples name something the app really has; either may
// be empty in an app with no model yet, and then the examples say how to make
// one.
func Help(app, get, list string) string {
	var b strings.Builder
	w := func(s string) { b.WriteString(s + "\n") }
	w(app + " console: every line is Go, and what you declare stays for the next one.")
	w("")
	w("Loaded:")
	w("  ctx     a context.Context, for anything that takes one")
	w("  s       the store, the one the controllers use")
	if get != "" && list != "" {
		w("            s." + get + `(ctx, "1")`)
		w("            s." + list + "(ctx, 20)")
		if e := Entity(get); e != "" && unicode.IsUpper(rune(e[0])) {
			w("            post, err := s.Create" + e + "(ctx, models." + e + "{...})  // fill in the fields")
		}
	} else {
		w("            no models yet: bogie g model post title:string")
	}
	w("  q       the raw sqlc queries, for what the store has no method for")
	if list != "" {
		w("            q." + list + "(ctx, 20)")
	}
	w("  db      the connection pool, for plain SQL")
	w("            var n int")
	w(`            db.QueryRow(ctx, "select count(*) from goose_db_version").Scan(&n)`)
	w("  models  the app's types; strings, strconv, fmt, errors and time are imported")
	w("")
	w("SQL: each statement the store, q or db runs is printed to stderr, as Rails does,")
	w("with its duration and arguments (hidden in production). sql shows whether it is")
	w("on, sql off and sql on switch it; start with --no-sql to begin without.")
	w("")
	w("Keys: Up and Down recall earlier lines (kept in .bogie/console_history),")
	w("Ctrl-A and Ctrl-E go to the start and end of a line, Ctrl-C drops the line.")
	w("Leave with exit, quit or Ctrl-D.")
	w("")
	w("The interpreter (yaegi) is Go 1.21-era: no inferred generic calls, little of")
	w("slices and maps, no min/max, no range-over-func. For those, put the code in")
	w("script/NAME.go (bogie g script NAME) and run it as real Go:")
	w("  bogie runner script/NAME.go")
	return b.String()
}
