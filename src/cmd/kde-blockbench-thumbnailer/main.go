package main

import (
	"fmt"
	"image/png"
	"os"
	"strconv"

	"github.com/zincles/kde-blockbench-thumbnailer/src/bbmodel"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kde-blockbench-thumbnailer:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: kde-blockbench-thumbnailer INPUT OUTPUT SIZE")
	}
	size, err := strconv.Atoi(args[2])
	if err != nil || size < 1 {
		return fmt.Errorf("invalid thumbnail size %q", args[2])
	}
	input, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular BBModel file")
	}
	img, err := bbmodel.RenderWithLocalTextures(input, input.Name(), min(size, bbmodel.MaxThumbnailSize))
	if err != nil {
		return err
	}
	output, err := os.OpenFile(args[1], os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer output.Close()
	outInfo, err := output.Stat()
	if err != nil {
		return err
	}
	if os.SameFile(info, outInfo) {
		return fmt.Errorf("input and output refer to the same file")
	}
	if err := output.Truncate(0); err != nil {
		return err
	}
	if err := png.Encode(output, img); err != nil {
		return err
	}
	return output.Close()
}
