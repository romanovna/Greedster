package receipt

import "image"

// Network runs a neural network on a picture of 3 colour planes, each h by w, and gives its output with the output's shape.
type Network func(input []float32, h, w int) (output []float32, shape []int, err error)

// Script reads lines printed in one alphabet, and in Latin letters and digits.
type Script struct {
	Read    Network
	Letters []string // what each class of the output after the first, blank one stands for
}

// Reader reads the text in pictures. The script of a receipt is not known before it is read, so each picture is read in
// the next one of Scripts.
type Reader struct {
	Find    Network // where the text is
	Scripts []Script
	turn    int
}

// Lines gives the text of the picture line by line, top to bottom.
func (r *Reader) Lines(picture *image.Gray) ([]string, error) { return nil, nil }
