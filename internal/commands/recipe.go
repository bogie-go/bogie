package commands

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/bogie-go/bogie/internal/recipes"
	"github.com/bogie-go/bogie/internal/scaffold"
)

const recipeUsage = `Usage: bogie recipe <command> [arguments]
       bogie r ...

Declarative third-party recipes: a bogie-recipe.yaml plus template files,
wired into this app with fenced inserts and 3-way patches. No install scripts.

  add NAME[@ref] [--pretend] [--var k=v] [--force]
                         fetch the recipe, add its packages, write its
                         files, insert its wiring, merge its patches,
                         record bogie.recipes.yaml
  remove NAME [--pretend] [--force]
                         strip the fenced wiring, reverse patches, delete
                         unmodified files (edited files stay unless --force),
                         leave db/migrate, drop the packages
  update NAME[@ref] [--pretend]
                         move an installed recipe to a newer ref
  list                   installed recipes, sources and refs
  info NAME[@ref]        the recipe's manifest, before installing

A bare name is github.com/bogie-go/NAME. A path with / is a repo URL.
./dir or an absolute path is a local recipe. When @ref is omitted, the
latest semver tag is used, or the default branch if the repo has no tags.
`

type varFlags map[string]string

func (v varFlags) String() string { return "" }

func (v varFlags) Set(s string) error {
	k, val, ok := strings.Cut(s, "=")
	if !ok || k == "" {
		return fmt.Errorf("--var wants name=value, got %q", s)
	}
	v[k] = val
	return nil
}

// Recipe handles `bogie recipe` and `bogie r`.
func Recipe(args []string, out io.Writer) error {
	if WantsHelp(args) || len(args) == 0 {
		_, _ = fmt.Fprint(out, recipeUsage)
		if len(args) == 0 {
			return fmt.Errorf("recipe: which command? (bogie recipe -h)")
		}
		return nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "add":
		return recipeAdd(rest, out)
	case "remove":
		return recipeRemove(rest, out)
	case "update":
		return recipeUpdate(rest, out)
	case "list":
		return recipeList(rest, out)
	case "info":
		return recipeInfo(rest, out)
	default:
		_, _ = fmt.Fprint(out, recipeUsage)
		return fmt.Errorf("recipe: unknown command %q", cmd)
	}
}

func recipeAdd(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("recipe add", flag.ContinueOnError)
	fs.SetOutput(out)
	pretend := fs.Bool("pretend", false, "report what would change and write nothing")
	force := fs.Bool("force", false, "overwrite files that differ")
	vars := varFlags{}
	fs.Var(vars, "var", "recipe var, name=value")
	fs.Usage = func() { _, _ = fmt.Fprint(out, recipeUsage) }
	positional, err := parseAnywhere(fs, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return fmt.Errorf("recipe add: NAME is required (bogie recipe -h)")
	}
	opts, err := recipeOpts(*pretend, *force, vars, out)
	if err != nil {
		return err
	}
	return recipes.Add(positional[0], opts)
}

func recipeRemove(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("recipe remove", flag.ContinueOnError)
	fs.SetOutput(out)
	pretend := fs.Bool("pretend", false, "report what would change and write nothing")
	force := fs.Bool("force", false, "delete files that were edited")
	fs.Usage = func() { _, _ = fmt.Fprint(out, recipeUsage) }
	positional, err := parseAnywhere(fs, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return fmt.Errorf("recipe remove: NAME is required (bogie recipe -h)")
	}
	opts, err := recipeOpts(*pretend, *force, nil, out)
	if err != nil {
		return err
	}
	return recipes.Remove(positional[0], opts)
}

func recipeUpdate(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("recipe update", flag.ContinueOnError)
	fs.SetOutput(out)
	pretend := fs.Bool("pretend", false, "report what would change and write nothing")
	vars := varFlags{}
	fs.Var(vars, "var", "recipe var, name=value")
	fs.Usage = func() { _, _ = fmt.Fprint(out, recipeUsage) }
	positional, err := parseAnywhere(fs, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return fmt.Errorf("recipe update: NAME is required (bogie recipe -h)")
	}
	opts, err := recipeOpts(*pretend, false, vars, out)
	if err != nil {
		return err
	}
	return recipes.Update(positional[0], opts)
}

func recipeList(args []string, out io.Writer) error {
	if WantsHelp(args) {
		_, _ = fmt.Fprint(out, recipeUsage)
		return nil
	}
	if len(args) > 0 {
		return fmt.Errorf("recipe list: takes no arguments")
	}
	root, err := appRoot(".")
	if err != nil {
		return err
	}
	return recipes.List(root, out)
}

func recipeInfo(args []string, out io.Writer) error {
	if WantsHelp(args) {
		_, _ = fmt.Fprint(out, recipeUsage)
		return nil
	}
	if len(args) != 1 {
		return fmt.Errorf("recipe info: NAME is required (bogie recipe -h)")
	}
	return recipes.Info(args[0], out)
}

func recipeOpts(pretend, force bool, vars map[string]string, out io.Writer) (recipes.Options, error) {
	root, err := appRoot(".")
	if err != nil {
		return recipes.Options{}, err
	}
	settings, err := readSettings(root)
	if err != nil {
		return recipes.Options{}, err
	}
	return recipes.Options{
		Root:    root,
		Out:     out,
		Pretend: pretend,
		Force:   force,
		Vars:    vars,
		Bogie:   Version(),
		App: scaffold.Vars{
			Name:          settings.Name,
			Module:        settings.Module,
			EnvPrefix:     scaffold.EnvPrefix(settings.Name),
			DBName:        scaffold.DBName(settings.Name),
			LayoutVersion: settings.Version,
			Jobs:          settings.Jobs,
			IDScheme:      string(settings.IDScheme),
		},
	}, nil
}

func parseAnywhere(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	return positional, nil
}
