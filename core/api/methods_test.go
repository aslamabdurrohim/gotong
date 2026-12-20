package api

import (
	"reflect"
	"sort"
)

// Methods lists the RPC method names (for tests).
func (s *Server) Methods() []string {
	t := reflect.TypeOf(s.Target)
	var out []string
	for i := 0; i < t.NumMethod(); i++ {
		if name := t.Method(i).Name; s.allowed(name) {
			out = append(out, name)
		}
	}
	out = append(out, ServerMethods...)
	sort.Strings(out)
	return out
}
