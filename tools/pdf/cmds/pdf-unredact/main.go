package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pdf"
)

func showUsage() {
	fmt.Println("Usage: pdf-unredact [options] <input.pdf> [output.pdf]")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("")
	fmt.Println("    -o <file>           output PDF (default <input>-unredacted.pdf)")
	fmt.Println("    -password <pw>      password for encrypted PDFs")
	fmt.Println("    -threshold <float>  dark fill threshold (default 0.2)")
	fmt.Println("    -min-size <float>   minimum box width/height in points (default 4)")
	fmt.Println("    -keep-annotations   keep redaction annotations")
	fmt.Println("    -no-images          do not remove dark image overlays")
	fmt.Println("    -no-revisions       do not extract earlier incremental revisions")
	fmt.Println("    -revisions-dir <d>  directory for extracted revisions")
	fmt.Println("")
	fmt.Println("Usage Notes:")
	fmt.Println("")
	fmt.Println("    This tool finds dark vector boxes, dark image overlays, and redaction")
	fmt.Println("    annotations that hide content in a PDF, removes them, and writes a new PDF.")
	fmt.Println("    Earlier incremental revisions are extracted to <input>-revisions/.")
	fmt.Println("")
	fmt.Println("Examples:")
	fmt.Println("")
	fmt.Println("    pdf-unredact evidence.pdf")
	fmt.Println("    pdf-unredact -o visible.pdf evidence.pdf")
	fmt.Println("")
}

func main() {
	var output string
	var password string
	var revisionsDir string
	var threshold float64
	var minSize float64
	var keepAnnotations bool
	var noImages bool
	var noRevisions bool

	flag.StringVar(&output, "o", "", "output PDF")
	flag.StringVar(&password, "password", "", "password for encrypted PDFs")
	flag.StringVar(&revisionsDir, "revisions-dir", "", "directory for extracted revisions")
	flag.Float64Var(&threshold, "threshold", 0.2, "dark fill threshold")
	flag.Float64Var(&minSize, "min-size", 4, "minimum box width/height in points")
	flag.BoolVar(&keepAnnotations, "keep-annotations", false, "keep redaction annotations")
	flag.BoolVar(&noImages, "no-images", false, "do not remove dark image overlays")
	flag.BoolVar(&noRevisions, "no-revisions", false, "do not extract earlier revisions")
	flag.Usage = showUsage
	flag.Parse()

	args := flag.Args()
	if len(args) < 1 || len(args) > 2 {
		showUsage()
		os.Exit(1)
	}

	input := strings.TrimSpace(args[0])
	if input == "" {
		fmt.Fprintln(os.Stderr, "ERROR: input PDF path is empty")
		os.Exit(1)
	}
	if strings.ToLower(filepath.Ext(input)) != ".pdf" {
		fmt.Fprintln(os.Stderr, "ERROR: input file must be a .pdf file")
		os.Exit(1)
	}

	if len(args) == 2 {
		if output != "" {
			fmt.Fprintln(os.Stderr, "ERROR: output specified both with -o and as a positional argument")
			os.Exit(1)
		}
		output = strings.TrimSpace(args[1])
	}
	if output == "" {
		output = strings.TrimSuffix(input, filepath.Ext(input)) + "-unredacted.pdf"
	}

	opts := pdf.Options{
		DarkThreshold:     threshold,
		MinSize:           minSize,
		Password:          password,
		KeepAnnotations:   keepAnnotations,
		SkipImageOverlays: noImages,
		SkipRevisions:     noRevisions,
		RevisionsDir:      revisionsDir,
	}

	stats, err := pdf.UnredactFile(input, output, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("> Input:  %s\n", input)
	fmt.Printf("> Output: %s\n", output)
	fmt.Printf("> Pages:  %d\n", stats.Pages)
	fmt.Printf("> Removed vector redaction boxes: %d\n", stats.Vectors)
	fmt.Printf("> Removed image overlays:         %d\n", stats.Images)
	fmt.Printf("> Removed annotations:            %d\n", stats.Annotations)
	if stats.Forms > 0 {
		fmt.Printf("> Form XObjects modified:         %d\n", stats.Forms)
	}
	for pageNr := 1; pageNr <= stats.Pages; pageNr++ {
		if n := stats.PerPage[pageNr]; n > 0 {
			fmt.Printf("> Page %d: %d overlay(s) removed\n", pageNr, n)
		}
	}
	if stats.Revisions > 0 {
		fmt.Printf("> Revisions extracted:            %d (%s)\n", stats.Revisions, stats.RevisionDir)
	}
	if stats.Vectors == 0 && stats.Images == 0 && stats.Annotations == 0 {
		fmt.Println("> No redaction overlays detected; wrote an unchanged copy.")
	}

	if len(stats.Warnings) > 0 {
		fmt.Fprintln(os.Stderr, "Warnings:")
		for _, warning := range stats.Warnings {
			fmt.Fprintf(os.Stderr, "    %s\n", warning)
		}
	}
}
