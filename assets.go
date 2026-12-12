// Package openmodelkit embeds the files of the specification that the omk CLI needs at run time:
// the manifest schema and the three standard test prompts.
package openmodelkit

import _ "embed"

// Schema is the JSON Schema of an omk.yaml manifest, version 0.1.
//
//go:embed schema/omk-0.1.schema.json
var Schema []byte

// Standard test prompts (spec §5.1), in the order they are run.
var (
	//go:embed spec/test/short.txt
	PromptShort string
	//go:embed spec/test/medium.txt
	PromptMedium string
	//go:embed spec/test/long.txt
	PromptLong string
)
