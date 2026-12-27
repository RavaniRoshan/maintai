package contracts

import "embed"

// FS embeds the canonical Draft 2020-12 JSON schemas for Maintainer v1 contracts.
//
//go:embed *.schema.json
var FS embed.FS
