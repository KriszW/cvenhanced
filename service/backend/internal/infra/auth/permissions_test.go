package auth

import (
	"slices"
	"testing"
)

const (
	permRead  Permission = "things.read"
	permWrite Permission = "things.write"
)

func registerTestMapping(t *testing.T) {
	t.Helper()
	Register([]Permission{permRead, permWrite}, RolePermissions{
		"Member": {permRead},
		"editor": {permRead, permWrite},
	})
	t.Cleanup(func() { Register(nil, nil) })
}

func TestPermissionsFor(t *testing.T) {
	registerTestMapping(t)
	tests := []struct {
		roles []string
		want  []Permission
	}{
		{nil, nil},
		{[]string{"member"}, []Permission{permRead}},
		{[]string{"MEMBER", "Editor"}, []Permission{permRead, permWrite}},
		{[]string{"admin"}, []Permission{permRead, permWrite, PermAuditView}},
		{[]string{"unknown"}, nil},
	}
	for _, tt := range tests {
		if got := PermissionsFor(tt.roles); !slices.Equal(got, tt.want) {
			t.Errorf("PermissionsFor(%v) = %v, want %v", tt.roles, got, tt.want)
		}
	}
}

func TestHasPermission(t *testing.T) {
	registerTestMapping(t)
	var nobody *TokenIdentity
	if nobody.HasPermission(permRead) {
		t.Error("nil identity has a permission")
	}
	member := &TokenIdentity{Roles: []string{"member"}}
	if !member.HasPermission(permRead) || member.HasPermission(permWrite) || member.HasPermission(PermAuditView) {
		t.Errorf("member permissions = %v", PermissionsFor(member.Roles))
	}
}

func TestAdminCanBeRestricted(t *testing.T) {
	Register([]Permission{permRead, permWrite}, RolePermissions{RoleAdmin: {permRead}})
	t.Cleanup(func() { Register(nil, nil) })
	if (&TokenIdentity{Roles: []string{"admin"}}).HasPermission(permWrite) {
		t.Error("explicit admin mapping was overridden")
	}
}

func TestSetRolePermissionsForTestRestores(t *testing.T) {
	registerTestMapping(t)
	restore := SetRolePermissionsForTest("tester", "extra.perm")
	if !(&TokenIdentity{Roles: []string{"tester"}}).HasPermission("extra.perm") {
		t.Fatal("test role not granted")
	}
	restore()
	if slices.Contains(AllPermissions(), "extra.perm") {
		t.Error("extra permission kept after restore")
	}
}

func TestDisplayNamePrefersTheNickname(t *testing.T) {
	if got := (&TokenIdentity{UserName: "user", Nickname: "Nick"}).DisplayName(); got != "Nick" {
		t.Errorf("DisplayName = %q", got)
	}
	if got := (&TokenIdentity{UserName: "user"}).DisplayName(); got != "user" {
		t.Errorf("DisplayName = %q", got)
	}
}
