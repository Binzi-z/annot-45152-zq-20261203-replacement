// Package schema embeds the published public synthetic JSON Schema so the
// offline CLI can print it without any filesystem dependency.
package schema

import _ "embed"

//go:embed logreview-case.schema.json
var CaseSchemaJSON []byte

// CaseSchema returns the embedded case schema document (pretty-printed as
// authored; it is already indented JSON).
func CaseSchema() []byte { return CaseSchemaJSON }
