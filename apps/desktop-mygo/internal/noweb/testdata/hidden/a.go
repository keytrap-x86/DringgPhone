// Package hidden gets a window through a helper in a file that imports MyGo and
// drives its page from a file that does not: only the type layer can see it.
package hidden

import "github.com/egoist/mygo"

func Win() *mygo.Window { return nil }
