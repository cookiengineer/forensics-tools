package main

import "fmt"
import "os"
import "strings"

import "archive/archiver"
import "archive/formats"

func showUsage() {

	fmt.Println("Usage: archive-pack [-f|--force] [--no-external] <file-or-directory> [output]")
	fmt.Println("")
	fmt.Println("Usage Notes:")
	fmt.Println("")
	fmt.Println("    Creates an archive from a directory or compresses a single file.")
	fmt.Println("")
	fmt.Println("    Directory archives always contain a single top-level folder named")
	fmt.Println("    after the source directory. Without an output argument, directories")
	fmt.Println("    are written to the current working directory as <foldername>.tar.gz.")
	fmt.Println("")
	fmt.Println("    Regular files are compressed with the raw .Z codec. Without an")
	fmt.Println("    output argument, files are written to the current working directory")
	fmt.Println("    as <filename>.Z.")
	fmt.Println("")
	fmt.Println("    The output format is selected from the output file extension.")
	fmt.Println("    Supported output formats: " + strings.Join(formats.WritableSuffixes(), ", "))
	fmt.Println("")
	fmt.Println("    .7z and .rar writing uses the external 7z and rar binaries when they")
	fmt.Println("    are installed. Use --no-external to forbid external fallback.")
	fmt.Println("")
	fmt.Println("Examples:")
	fmt.Println("")
	fmt.Println("    # creates ./evidence.tar.gz")
	fmt.Println("    archive-pack /cases/evidence")
	fmt.Println("")
	fmt.Println("    # creates ./evidence.tar.Z")
	fmt.Println("    archive-pack /cases/evidence ./evidence.tar.Z")
	fmt.Println("")
	fmt.Println("    # creates ./notes.txt.Z")
	fmt.Println("    archive-pack /cases/notes.txt")
	fmt.Println("")
	fmt.Println("    # creates ./evidence.7z using the external 7z binary")
	fmt.Println("    archive-pack /cases/evidence ./evidence.7z")
	fmt.Println("")

}

func parseArgs(args []string) (bool, bool, []string) {

	var force bool
	var no_external bool
	positional := make([]string, 0)

	for _, argument := range args {

		switch argument {
		case "-f", "--force":
			force = true
		case "--no-external":
			no_external = true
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

	return force, no_external, positional

}

func main() {

	force, no_external, args := parseArgs(os.Args[1:])

	if len(args) < 1 || len(args) > 2 {

		showUsage()
		os.Exit(1)

	}

	options := archiver.Options{
		Force:      force,
		NoExternal: no_external,
	}

	if len(args) == 2 {
		options.Output = args[1]
	}

	output, stats, err := archiver.Pack(args[0], options)

	if err != nil {

		fmt.Fprintln(os.Stderr, "ERROR: "+err.Error())
		os.Exit(1)

	}

	fmt.Printf("> Created \"%s\"\n", output)
	fmt.Printf("> Entries: %d files, %d directories, %d symbolic links\n", stats.Files, stats.Dirs, stats.Symlinks)
	fmt.Printf("> Uncompressed bytes: %d\n", stats.Bytes)

	if stats.Skipped > 0 {
		fmt.Printf("> Skipped special entries: %d\n", stats.Skipped)
	}

	os.Exit(0)

}
