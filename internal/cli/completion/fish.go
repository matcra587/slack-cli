package completion

import (
	"strconv"
	"strings"

	"github.com/gechr/clib/complete"
)

// clib matches a nested command anywhere in the token list. Match each
// condition at its own depth so a sibling name or flag value cannot select
// another command's flags (e.g. message delete vs message scheduled delete).
func generateFish(gen *complete.Generator) (string, error) {
	script, err := complete.GenerateFish(gen)
	if err != nil {
		return "", err
	}
	const predicate = "__slick_using_subcommand "
	var out strings.Builder
	out.WriteString(fishSubcommandAt)
	for line := range strings.Lines(script) {
		for depth := 2; ; depth++ {
			before, after, found := strings.Cut(line, predicate)
			out.WriteString(before)
			if !found {
				break
			}
			out.WriteString("__slick_subcommand_at " + strconv.Itoa(depth) + " ")
			line = after
		}
	}
	return out.String(), nil
}

const fishSubcommandAt = `function __slick_subcommand_at
    set -l depth $argv[1]
    set -l names $argv[2..]
    set -l words (__slick_needs_command)
    while test $depth -gt 1
        set -q words[1]; or return 1
        argparse -s (__slick_global_optspecs) -- $words[2..] 2>/dev/null; or return 1
        set words $argv
        set depth (math "$depth - 1")
    end
    set -q words[1]; and contains -- $words[1] $names
end

`
