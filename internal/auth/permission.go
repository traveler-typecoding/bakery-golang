package auth

// RoleSuperAdmin is the root role. It passes every RequirePermission and
// RequireRole check without any rows in auth.role_permissions, and it is the
// only role that may manage roles and permissions. Only cmd/seed grants it;
// an endpoint that assigns roles must refuse to grant it.
const RoleSuperAdmin = "super_admin"

// The actions allowed in auth.permissions.action.
const (
	ActionCreate = "create"
	ActionRead   = "read"
	ActionUpdate = "update"
	ActionDelete = "delete"
)

// Actions lists every action, in display order.
var Actions = []string{ActionCreate, ActionRead, ActionUpdate, ActionDelete}

// Resources lists everything that can be granted. cmd/seed inserts one
// auth.permissions row per resource and action. Add a resource here together
// with its endpoints, then run cmd/seed again.
var Resources = []string{
	"outlets",
	"positions",
	"employees",
	"suppliers",
	"units",
	"item_categories",
	"items",
	"customers",
}

// PermissionCode is how a permission appears in the access token and in the
// API, e.g. PermissionCode("outlets", "create") == "outlets.create".
func PermissionCode(resource, action string) string {
	return resource + "." + action
}

// Grants are what a user may do: their role codes and their effective
// permission codes (roles combined, then the user's own allow/deny overrides).
type Grants struct {
	Roles       []string
	Permissions []string
}
