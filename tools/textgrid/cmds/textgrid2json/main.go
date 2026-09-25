package main

import "encoding/json"
import "io/ioutil"
import "log"
import "os"
import "textgrid/parsers/textgrid"

func main() {

	if len(os.Args) < 2 {
		log.Fatal("Usage: textgrid2json input.TextGrid")
	}

	inputFile := os.Args[1]

	data, err := ioutil.ReadFile(inputFile)
	if err != nil {
		log.Fatal(err)
	}

	parsed, err := textgrid.Parse(data, "phones")
	if err != nil {
		log.Fatal(err)
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "\t") // pretty print

	if err := encoder.Encode(parsed); err != nil {
		log.Fatal(err)
	}

}
