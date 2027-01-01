package api_test

import (
	"reflect"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/backend"
)

// Every RPC method has exactly one role, and the lists name no method that
// is gone. When this fails for a new method, add it to MemberMethods (anyone
// who can chat may call it) or AdminMethods (it changes how the server or
// its agents are set up) in roles.go.
func TestRoles_EveryMethodHasOne(t *testing.T) {
	rpc := map[string]bool{}
	bt := reflect.TypeOf(&backend.Backend{})
	for i := 0; i < bt.NumMethod(); i++ {
		if name := bt.Method(i).Name; !api.Hidden[name] {
			rpc[name] = true
		}
	}
	for _, name := range append(append([]string(nil), api.ServerMethods...), api.AccountMethods...) {
		rpc[name] = true
	}
	for name := range rpc {
		if api.MemberMethods[name] && api.AdminMethods[name] {
			t.Errorf("%s is in both MemberMethods and AdminMethods", name)
		}
		if _, ok := api.MethodRole(name); !ok {
			t.Errorf("%s has no role: add it to MemberMethods or AdminMethods in core/api/roles.go", name)
		}
	}
	for _, list := range []map[string]bool{api.MemberMethods, api.AdminMethods} {
		for name := range list {
			if !rpc[name] {
				t.Errorf("%s is in a role list but is not an RPC method (any more)", name)
			}
		}
	}
}

// Changing keys, tools or sign-in is never a member's job.
func TestRoles_RiskyMethodsAreAdmin(t *testing.T) {
	for name := range api.NeedsConfirm {
		r, _ := api.MethodRole(name)
		switch name {
		case "TurnOffTwoFactor", "NewBackupCodes", "NewPairCode", "RemoveDevice":
			continue // a person's own account and devices
		}
		if r != api.RoleAdmin {
			t.Errorf("%s needs \"confirm it's you\" but its role is %q", name, r)
		}
	}
}
