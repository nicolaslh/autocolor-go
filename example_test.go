package autocolor_test

import (
	"context"
	"log"

	autocolor "github.com/nicolaslh/autocolor-go"
)

func ExampleProcessor_ProcessFile() {
	config := autocolor.DefaultConfig()
	config.CLAHE.Enabled = true
	processor, err := autocolor.New(config)
	if err != nil {
		log.Fatal(err)
	}
	_, _ = processor.ProcessFile(
		context.Background(),
		"input.jpg",
		"output.tif",
		autocolor.DefaultEncodeOptions(autocolor.FormatTIFF),
	)
}
