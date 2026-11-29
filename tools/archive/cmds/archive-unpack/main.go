package main

import "fmt"
import "os"
import "strings"

import "archive/archiver"
import "archive/formats"

func showUsage() {

	fmt.Println("Usage: archive-unpack [-f|--force] <archive> [output]")
	fmt.Println("")
	fmt.Println("Usage Notes:")
	fmt.Println("")
	fmt.Println("    Detects and extracts a supported archive. Container archives are")
	fmt.Println("    unpacked into ./<archive-stem>/ in the current working directory.")
	fmt.Println("")
	fmt.Println("    Raw single-file compression formats are decompressed next to the")
	fmt.Println("    input file. For example, /cases/foo.txt.gz becomes /cases/foo.txt.")
	fmt.Println("")
	fmt.Println("    Symbolic links are recreated as symbolic links and are never followed.")
	fmt.Println("    Supported formats: " + strings.Join(formats.SupportedSuffixes(), ", "))
	fmt.Println("")
	fmt.Println("Examples:")
	fmt.Println("")
	fmt.Println("    # creates ./evidence/")
	fmt.Println("    archive-unpack /cases/evidence.tar.gz")
	fmt.Println("")
	fmt.Println("    # creates ./restored/")
	fmt.Println("    archive-unpack /cases/evidence.zip ./restored")
	fmt.Println("")

}

func parseArgs(args []string) (bool, []string) {

	var force bool
	positional := make([]string, 0)

	for _, argument := range args {

		switch argument {
		case "-f", "--force":
			force = true
		case "-h", "--help":
			showUsage()
			os.Exit(0)
		default:

			if strings.HasPrefix(argument, "-") {

				fmt.Fprintln(os.Stderr, "ERROR: Unknown option \""+argument+"\"")
				showUsage()
				os.Exit(1)

			}

			positional = append(positional, argument)

		}

	}

	return force, positional

}

func main() {

	force, args := parseArgs(os.Args[1:])

	if len(args) < 1 || len(args) > 2 {

		showUsage()
		os.Exit(1)

	}

	options := archiver.Options{
		Force: force,
	}

	if len(args) == 2 {
		options.Output = args[1]
	}

	output, stats, err := archiver.Unpack(args[0], options)

	if err != nil {

		fmt.Fprintln(os.Stderr, "ERROR: "+err.Error())
		os.Exit(1)

	}

	fmt.Printf("> Extracted to \"%s\"\n", output)
	fmt.Printf("> Entries: %d files, %d directories, %d symbolic links\n", stats.Files, stats.Dirs, stats.Symlinks)
	fmt.Printf("> Uncompressed bytes: %d\n", stats.Bytes)

	if stats.Skipped > 0 {
		fmt.Printf("> Skipped special entries: %d\n", stats.Skipped)
	}

	os.Exit(0)

}
