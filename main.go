package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func reorderArgs(args []string) []string {
	flagsWithVal := map[string]bool{
		"--limit":       true,
		"-limit":        true,
		"--threads":     true,
		"-threads":      true,
		"--prompt-file": true,
		"-prompt-file":  true,
		"--output-dir":  true,
		"-output-dir":   true,
		"--cwd":         true,
		"-cwd":          true,
		"--regex":       true,
		"-regex":        true,
	}

	var flags []string
	var posArgs []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			flags = append(flags, arg)
			if flagsWithVal[arg] && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
		} else {
			posArgs = append(posArgs, arg)
		}
	}

	return append(flags, posArgs...)
}

func printGlobalHelp() {
	fmt.Println("Hub Search - GitHub Privacy Search & Validation Tool")
	fmt.Println("\nUsage:")
	fmt.Println("  hub-search <command> [arguments]")
	fmt.Println("\nAvailable commands:")
	fmt.Println("  search   Search GitHub for code.")
	fmt.Println("  clean    Extract keys from raw search results.")
	fmt.Println("  verify   Verify validity of extracted keys.")
	fmt.Println("  task     Run a full automated task (Search -> Clean -> Verify).")
	fmt.Println("\nGlobal Flags:")
	fmt.Println("  --r2      Enable Cloudflare R2 upload (requires credentials in env).")
	fmt.Println("  --verbose Enable verbose output for key verification (shows raw API responses).")
	fmt.Println("\nUse \"hub-search <command> --help\" for more information about a command.")
}

func main() {
	if len(os.Args) < 2 {
		printGlobalHelp()
		os.Exit(1)
	}

	command := os.Args[1]

	var useR2 bool
	var verbose bool
	for _, arg := range os.Args {
		if arg == "--r2" || arg == "-r2" {
			useR2 = true
		}
		if arg == "--verbose" || arg == "-verbose" {
			verbose = true
		}
	}
	var r2Client *R2Client

	initR2IfEnabled := func() {
		if useR2 {
			var err error
			r2Client, err = NewR2Client()
			if err != nil {
				fmt.Printf("[!] Cloudflare R2 initialization failed:\n%v\n", err)
				os.Exit(1)
			}
		}
	}

	switch command {
	case "search":
		searchCmd := flag.NewFlagSet("search", flag.ExitOnError)
		limit := searchCmd.Int("limit", 30, "Results limit")
		regex := searchCmd.String("regex", "", "Optional regex for local filtering")
		enum := searchCmd.Bool("enum", false, "Enable enumeration mode")
		var localR2 bool
		searchCmd.BoolVar(&localR2, "r2", false, "Enable Cloudflare R2 upload")

		_ = searchCmd.Parse(reorderArgs(os.Args[2:]))
		if localR2 {
			useR2 = true
		}

		args := searchCmd.Args()
		if len(args) < 1 {
			fmt.Println("Error: Missing search query.")
			fmt.Println("Usage: hub-search search <query> [--limit 30] [--regex <regex>] [--enum] [--r2]")
			os.Exit(1)
		}

		initR2IfEnabled()
		runSearch(args[0], *limit, *regex, *enum, "", r2Client)

	case "clean":
		cleanCmd := flag.NewFlagSet("clean", flag.ExitOnError)
		var localR2 bool
		cleanCmd.BoolVar(&localR2, "r2", false, "Enable Cloudflare R2 upload")

		_ = cleanCmd.Parse(reorderArgs(os.Args[2:]))
		if localR2 {
			useR2 = true
		}

		args := cleanCmd.Args()
		if len(args) < 2 {
			fmt.Println("Error: Missing required arguments.")
			fmt.Println("Usage: hub-search clean <input_dir> <output_file> [--r2]")
			os.Exit(1)
		}

		initR2IfEnabled()
		runClean(args[0], args[1], r2Client)

	case "verify":
		verifyCmd := flag.NewFlagSet("verify", flag.ExitOnError)
		outputDir := verifyCmd.String("output-dir", "", "Output directory for valid keys (defaults to current dir)")
		threads := verifyCmd.Int("threads", 5, "Number of concurrent threads")
		promptFile := verifyCmd.String("prompt-file", "", "Optional file with custom prompt content")
		var localVerbose bool
		verifyCmd.BoolVar(&localVerbose, "verbose", false, "Show verbose API responses")
		var localR2 bool
		verifyCmd.BoolVar(&localR2, "r2", false, "Enable Cloudflare R2 upload")

		_ = verifyCmd.Parse(reorderArgs(os.Args[2:]))
		if localR2 {
			useR2 = true
		}
		if localVerbose {
			verbose = true
		}

		args := verifyCmd.Args()
		if len(args) < 1 {
			fmt.Println("Error: Missing input file.")
			fmt.Println("Usage: hub-search verify <input_file> [--output-dir <output_dir>] [--threads 5] [--prompt-file <prompt_file>] [--r2] [--verbose]")
			os.Exit(1)
		}

		initR2IfEnabled()
		runVerify(args[0], *outputDir, *threads, *promptFile, r2Client, verbose)

	case "task":
		taskCmd := flag.NewFlagSet("task", flag.ExitOnError)
		cwd := taskCmd.String("cwd", "", "Optional working directory (defaults to current)")
		limit := taskCmd.Int("limit", 30, "Search limit per query")
		threads := taskCmd.Int("threads", 5, "Verification threads")
		var localVerbose bool
		taskCmd.BoolVar(&localVerbose, "verbose", false, "Show verbose API responses")
		var localR2 bool
		taskCmd.BoolVar(&localR2, "r2", false, "Enable Cloudflare R2 upload")

		_ = taskCmd.Parse(reorderArgs(os.Args[2:]))
		if localR2 {
			useR2 = true
		}
		if localVerbose {
			verbose = true
		}

		args := taskCmd.Args()
		if len(args) < 1 {
			fmt.Println("Error: Missing search query.")
			fmt.Println("Usage: hub-search task <query> [--cwd <cwd>] [--limit 30] [--threads 5] [--r2] [--verbose]")
			os.Exit(1)
		}

		initR2IfEnabled()
		runTask(args[0], *cwd, *limit, *threads, r2Client, verbose)

	case "help", "-h", "--help":
		printGlobalHelp()

	default:
		fmt.Printf("Unknown command: %s\n\n", command)
		printGlobalHelp()
		os.Exit(1)
	}
}
