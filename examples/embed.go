// Package examples embeds the example projects; `cuttle new` copies them.
package examples

import "embed"

//go:embed tank minimal modbus
var FS embed.FS
