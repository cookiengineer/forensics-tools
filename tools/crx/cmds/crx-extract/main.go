package main

import "crx"
import "fmt"
import "io"
import "os"
import "strconv"
import "strings"

func showUsage() {

	fmt.Println("Usage: crx-extract <extension.crx>")
	fmt.Println("")
	fmt.Println("Usage Notes:")
	fmt.Println("")
	fmt.Println("    This tool extracts a .crx file's ZIP data into a .zip file in the same folder.")
	fmt.Println("")
	fmt.Println("Examples:")
	fmt.Println("")
	fmt.Println("    # creates ~/Downloads/ublock-origin.zip")
	fmt.Println("    crx-extract ~/Downloads/ublock-origin.crx")
	fmt.Println("")

}

func main() {

	var input string
	var output string

	if len(os.Args) == 2 {

		if strings.HasSuffix(os.Args[1], ".crx") {

			input = strings.TrimSpace(os.Args[1])
			output = input[0:strings.LastIndex(input, ".crx")] + ".zip"

		} else {

			fmt.Fprintln(os.Stderr, "ERROR: First argument has to be a CRX file")

			showUsage()
			os.Exit(1)

		}

	} else {

		showUsage()
		os.Exit(1)

	}

	file, err0 := os.Open(input)

	if err0 != nil {

		fmt.Fprintln(os.Stderr, "ERROR: Cannot open \""+input+"\"")
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err0)
		os.Exit(1)

	}

	defer file.Close()

	info, err1 := file.Stat()

	if err1 != nil {

		fmt.Fprintln(os.Stderr, "ERROR: Cannot stat \""+input+"\"")
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err1)
		os.Exit(1)

	}

	payload, err2 := crx.Parse(file, info.Size())

	if err2 != nil {

		fmt.Fprintln(os.Stderr, "ERROR: Unsupported CRX file format")
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err2)
		os.Exit(1)

	}

	fmt.Println("Detected cr24 (v" + strconv.Itoa(payload.Version) + ") file format")
	fmt.Println("> Payload offset:    " + strconv.FormatInt(payload.Offset, 10) + " bytes")
	fmt.Println("> ZIP data length:   " + strconv.FormatInt(payload.Size, 10) + " bytes")
	fmt.Println("")

	output_file, err3 := os.Create(output)

	if err3 != nil {

		fmt.Fprintln(os.Stderr, "ERROR: Cannot write to \""+output+"\"")
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err3)
		os.Exit(1)

	}

	defer output_file.Close()

	payload_reader := io.NewSectionReader(file, payload.Offset, payload.Size)

	_, err4 := io.Copy(output_file, payload_reader)

	if err4 != nil {

		fmt.Fprintln(os.Stderr, "ERROR: Cannot write to \""+output+"\"")
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err4)
		os.Exit(1)

	}

	fmt.Println("> Exported CRX file to \"" + output + "\"")
	os.Exit(0)

}
