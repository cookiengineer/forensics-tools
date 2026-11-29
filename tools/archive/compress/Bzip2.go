package compress

import "io"

import "github.com/dsnet/compress/bzip2"

func NewBzip2Writer(w io.Writer) (io.WriteCloser, error) {

	return bzip2.NewWriter(w, &bzip2.WriterConfig{
		Level: bzip2.DefaultCompression,
	})

}
