//go:build ruleguard

package ruleguard

import "github.com/quasilyte/go-ruleguard/dsl"

func CommandOutput(m dsl.Matcher) {
	production := func() bool {
		return m.File().PkgPath.Matches(`^github\.com/matcra587/slack-cli/(cmd/slick|internal/cli|api|auth)(/|$)`) &&
			!m.File().Name.Matches(`_test\.go$`)
	}
	m.Match(`fmt.Print($*_)`, `fmt.Println($*_)`, `fmt.Printf($*_)`, `print($*_)`, `println($*_)`).
		Where(production()).
		Report("use the caller's writer to preserve output routing and write errors")

	// main wires process streams and handles the exit code. Completion can
	// also run outside the normal command lifecycle.
	main := func() bool {
		return m.File().PkgPath.Matches(`/cmd/slick$`) && m.File().Name.Matches(`^main\.go$`)
	}
	m.Match(`os.Exit($_)`).
		Where(production() && !main()).
		Report("return the error to main so it can set the exit code")
	m.Match(`$pkg.Stdout`, `$pkg.Stderr`, `$pkg.Stdin`).
		Where(production() && !main() && m["pkg"].Object.Is("PkgName") && m["$$"].Type.Is("*os.File") &&
			!(m.File().PkgPath.Matches(`/internal/cli/completion$`) && m.File().Name.Matches(`^output\.go$`))).
		Report("use the caller's streams to keep command I/O isolated")
}

func LoggerOutput(m dsl.Matcher) {
	m.Import("github.com/gechr/clog")
	outsideOutput := func() bool {
		return !m.File().Name.Matches(`_test\.go$`) &&
			!(m.File().PkgPath.Matches(`/internal/cli/output$`) && m.File().Name.Matches(`^(plain_)?output\.go$`))
	}
	const advice = "use BuildBaseLoggers or withPlainOutput to preserve terminal detection and write errors"
	m.Match(`clog.NewOutput($*_)`, `clog.Stdout($_)`, `clog.Stderr($_)`).
		Where(outsideOutput()).
		Report(advice)
	m.Match(`$logger.SetOutputWriter($_)`, `$logger.SetOutput($_)`, `$logger.SetColorMode($_)`).
		Where(outsideOutput() && m["logger"].Type.Is("*clog.Logger")).
		Report(advice)
}
