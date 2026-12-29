package access

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bakery-golang/internal/auth"
)

const (
	maxRoleNameLen   = 100
	maxFullNameLen   = 100
	maxEmployeeNoLen = 50
	maxNoteLen       = 500
)

// roleCode: lowercase letters, digits and underscores, starting with a
// letter, 2 to 50 characters, e.g. "staff", "store_manager".
var roleCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,49}$`)

// usernamePattern: 3 to 50 lowercase letters, digits, dots, dashes or
// underscores, starting with a letter or digit, e.g. "lucky", "alice.w".
// Lowercase only, so "Lucky" and "lucky" can't become two accounts.
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,49}$`)

// CreateUserInput is a new user as sent by the client.
type CreateUserInput struct {
	Username   string
	Password   string
	FullName   string
	EmployeeNo string
	HireDate   string // YYYY-MM-DD; empty means today
	Roles      []string
	OutletID   int64 // first job: both set, or both 0 for none
	PositionID int64
}

// store is what the service needs from the database (*Repository).
type store interface {
	ListPermissions(ctx context.Context) ([]Permission, error)
	ListRoles(ctx context.Context) ([]Role, error)
	GetRole(ctx context.Context, id int64) (Role, error)
	CreateRole(ctx context.Context, code, name string) (int64, error)
	RenameRole(ctx context.Context, id int64, name string) error
	ReplaceRolePermissions(ctx context.Context, roleID int64, codes []string, grantedBy int64) error
	DeleteRole(ctx context.Context, id int64) error
	ListUsers(ctx context.Context) ([]UserSummary, error)
	GetUser(ctx context.Context, id int64) (UserSummary, error)
	CreateUser(ctx context.Context, u NewUser, grantedBy int64) (int64, error)
	UpdateUser(ctx context.Context, id int64, u UserUpdate) error
	SetPassword(ctx context.Context, id int64, passwordHash string) error
	ListOverrides(ctx context.Context, userID int64) ([]Override, error)
	ListAssignments(ctx context.Context, userID int64) ([]Assignment, error)
	ListJobHistory(ctx context.Context, userID int64) ([]Assignment, error)
	AddAssignment(ctx context.Context, userID int64, a NewAssignment, createdBy int64) error
	EndAssignment(ctx context.Context, userID, assignmentID int64, validTo time.Time) error
	ReplaceUserRoles(ctx context.Context, userID int64, codes []string, grantedBy int64) error
	ReplaceUserOverrides(ctx context.Context, userID int64, overrides []Override, grantedBy int64) error
}

// effectivePermissions resolves a user's final permission list; it is
// *auth.Repository, so the API shows exactly what goes into the token.
type effectivePermissions interface {
	PermissionCodes(ctx context.Context, userID int64) ([]string, error)
}

// Service holds the rules for managing roles and permissions. It knows
// nothing about HTTP. Callers are already checked to be super admins.
type Service struct {
	store     store
	effective effectivePermissions
	hash      func(password string) (string, error) // auth.HashPassword
	now       func() time.Time
}

func NewService(repo *Repository, authRepo *auth.Repository) *Service {
	return &Service{store: repo, effective: authRepo, hash: auth.HashPassword, now: time.Now}
}

func (s *Service) ListPermissions(ctx context.Context) ([]Permission, error) {
	return s.store.ListPermissions(ctx)
}

func (s *Service) ListRoles(ctx context.Context) ([]Role, error) {
	return s.store.ListRoles(ctx)
}

func (s *Service) GetRole(ctx context.Context, id int64) (Role, error) {
	return s.store.GetRole(ctx, id)
}

// CreateRole adds a role without permissions; set them with SetRolePermissions.
func (s *Service) CreateRole(ctx context.Context, code, name string) (Role, error) {
	code = strings.TrimSpace(code)
	if !roleCode.MatchString(code) {
		return Role{}, invalid("code must be 2 to 50 lowercase letters, digits or underscores, starting with a letter")
	}
	if code == auth.RoleSuperAdmin {
		return Role{}, invalid("the code %s is reserved", auth.RoleSuperAdmin)
	}
	name, err := cleanName(name)
	if err != nil {
		return Role{}, err
	}
	id, err := s.store.CreateRole(ctx, code, name)
	if err != nil {
		return Role{}, err
	}
	return s.store.GetRole(ctx, id)
}

// RenameRole changes the display name. The code can't change, because it is
// in issued access tokens.
func (s *Service) RenameRole(ctx context.Context, id int64, name string) (Role, error) {
	name, err := cleanName(name)
	if err != nil {
		return Role{}, err
	}
	if err := s.editableRole(ctx, id); err != nil {
		return Role{}, err
	}
	if err := s.store.RenameRole(ctx, id, name); err != nil {
		return Role{}, err
	}
	return s.store.GetRole(ctx, id)
}

// SetRolePermissions makes the role grant exactly these permission codes.
func (s *Service) SetRolePermissions(ctx context.Context, actorID, id int64, codes []string) (Role, error) {
	if err := s.editableRole(ctx, id); err != nil {
		return Role{}, err
	}
	if err := s.store.ReplaceRolePermissions(ctx, id, unique(codes), actorID); err != nil {
		return Role{}, err
	}
	return s.store.GetRole(ctx, id)
}

// DeleteRole deletes a role that no user holds.
func (s *Service) DeleteRole(ctx context.Context, id int64) error {
	if err := s.editableRole(ctx, id); err != nil {
		return err
	}
	return s.store.DeleteRole(ctx, id)
}

func (s *Service) ListUsers(ctx context.Context) ([]UserSummary, error) {
	return s.store.ListUsers(ctx)
}

// UserAccess returns the user's roles, overrides and effective permissions.
func (s *Service) UserAccess(ctx context.Context, userID int64) (UserAccess, error) {
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return UserAccess{}, err
	}
	overrides, err := s.store.ListOverrides(ctx, userID)
	if err != nil {
		return UserAccess{}, err
	}
	perms, err := s.effective.PermissionCodes(ctx, userID)
	if err != nil {
		return UserAccess{}, err
	}
	jobs, err := s.store.ListAssignments(ctx, userID)
	if err != nil {
		return UserAccess{}, err
	}
	history, err := s.store.ListJobHistory(ctx, userID)
	if err != nil {
		return UserAccess{}, err
	}
	return UserAccess{
		UserSummary:  u,
		IsSuperAdmin: slices.Contains(u.Roles, auth.RoleSuperAdmin),
		Overrides:    overrides,
		Permissions:  perms,
		Assignments:  jobs,
		JobHistory:   history,
	}, nil
}

// CreateUser creates the employee record and the login, with the given roles
// (super_admin can't be given here). With an outlet and a position, the
// employee also gets that job as their primary assignment from the hire
// date. Both must be active.
func (s *Service) CreateUser(ctx context.Context, actorID int64, in CreateUserInput) (UserAccess, error) {
	username, err := cleanUsername(in.Username)
	if err != nil {
		return UserAccess{}, err
	}
	fullName, err := cleanText("full name", in.FullName, maxFullNameLen)
	if err != nil {
		return UserAccess{}, err
	}
	employeeNo, err := cleanText("employee number", in.EmployeeNo, maxEmployeeNoLen)
	if err != nil {
		return UserAccess{}, err
	}
	hired := s.now()
	if d := strings.TrimSpace(in.HireDate); d != "" {
		if hired, err = time.Parse(time.DateOnly, d); err != nil {
			return UserAccess{}, invalid("hire date must be YYYY-MM-DD")
		}
	}
	roles := unique(in.Roles)
	if slices.Contains(roles, auth.RoleSuperAdmin) {
		return UserAccess{}, invalid("the %s role can only be given with cmd/seed", auth.RoleSuperAdmin)
	}
	if in.OutletID < 0 || in.PositionID < 0 {
		return UserAccess{}, invalid("outlet_id and position_id must be positive numbers")
	}
	if (in.OutletID == 0) != (in.PositionID == 0) {
		return UserAccess{}, invalid("choose both an outlet and a position, or neither")
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return UserAccess{}, invalid("%s", err.Error())
	}
	hash, err := s.hash(in.Password)
	if err != nil {
		return UserAccess{}, err
	}
	id, err := s.store.CreateUser(ctx, NewUser{
		Username: username, PasswordHash: hash, FullName: fullName,
		EmployeeNo: employeeNo, HireDate: hired, Roles: roles,
		OutletID: in.OutletID, PositionID: in.PositionID,
	}, actorID)
	if err != nil {
		return UserAccess{}, err
	}
	return s.UserAccess(ctx, id)
}

// UpdateUser changes the username, full name and whether the login is
// active. A super admin can't deactivate their own login, so the last one
// can't lock everyone out.
func (s *Service) UpdateUser(ctx context.Context, actorID, userID int64, u UserUpdate) (UserAccess, error) {
	var err error
	if u.Username, err = cleanUsername(u.Username); err != nil {
		return UserAccess{}, err
	}
	if u.FullName, err = cleanText("full name", u.FullName, maxFullNameLen); err != nil {
		return UserAccess{}, err
	}
	if userID == actorID && !u.LoginActive {
		return UserAccess{}, invalid("you can't deactivate your own login")
	}
	if err := s.store.UpdateUser(ctx, userID, u); err != nil {
		return UserAccess{}, err
	}
	return s.UserAccess(ctx, userID)
}

// AddAssignmentInput is a job to give an existing user, as sent by the client.
type AddAssignmentInput struct {
	OutletID     int64
	PositionID   int64
	ValidFrom    string // YYYY-MM-DD; empty means today
	IsPrimary    bool
	ChangeReason string
	Note         string
}

// AddAssignment gives the user's employee record a job (a position at an
// outlet) from ValidFrom. As the main job it replaces the current main job,
// which ends on ValidFrom, e.g. for a promotion or transfer. Otherwise it is
// an extra job next to the others. The outlet and position must be active
// and ValidFrom can't be before the hire date.
func (s *Service) AddAssignment(ctx context.Context, actorID, userID int64, in AddAssignmentInput) (UserAccess, error) {
	if in.OutletID <= 0 || in.PositionID <= 0 {
		return UserAccess{}, invalid("outlet_id and position_id must be positive numbers")
	}
	reason := strings.TrimSpace(in.ChangeReason)
	if !slices.Contains(ChangeReasons, reason) {
		return UserAccess{}, invalid("change_reason must be one of: %s", strings.Join(ChangeReasons, ", "))
	}
	from := s.today()
	if d := strings.TrimSpace(in.ValidFrom); d != "" {
		var err error
		if from, err = time.Parse(time.DateOnly, d); err != nil {
			return UserAccess{}, invalid("start date must be YYYY-MM-DD")
		}
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxNoteLen {
		return UserAccess{}, invalid("note must be at most %d characters", maxNoteLen)
	}
	err := s.store.AddAssignment(ctx, userID, NewAssignment{
		OutletID: in.OutletID, PositionID: in.PositionID, ValidFrom: from,
		IsPrimary: in.IsPrimary, ChangeReason: reason, Note: note,
	}, actorID)
	if err != nil {
		return UserAccess{}, err
	}
	return s.UserAccess(ctx, userID)
}

// EndAssignment ends one of the user's jobs: validTo is the first day
// without it. Ending a job on its start date removes it, because it never
// applied; that is how a wrongly entered job is fixed.
func (s *Service) EndAssignment(ctx context.Context, userID, assignmentID int64, validTo string) (UserAccess, error) {
	to, err := time.Parse(time.DateOnly, strings.TrimSpace(validTo))
	if err != nil {
		return UserAccess{}, invalid("end date must be YYYY-MM-DD")
	}
	if err := s.store.EndAssignment(ctx, userID, assignmentID, to); err != nil {
		return UserAccess{}, err
	}
	return s.UserAccess(ctx, userID)
}

// today is the current date (midnight UTC), like a parsed YYYY-MM-DD.
func (s *Service) today() time.Time {
	y, m, d := s.now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// SetPassword gives the user a new password and logs them out everywhere.
func (s *Service) SetPassword(ctx context.Context, userID int64, password string) error {
	if err := auth.ValidatePassword(password); err != nil {
		return invalid("%s", err.Error())
	}
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	return s.store.SetPassword(ctx, userID, hash)
}

// SetUserRoles makes the user hold exactly these roles. super_admin can't be
// given or taken away here; only cmd/seed grants it, so the API can't create
// a second root user or lock the last one out.
func (s *Service) SetUserRoles(ctx context.Context, actorID, userID int64, codes []string) (UserAccess, error) {
	codes = unique(codes)
	if slices.Contains(codes, auth.RoleSuperAdmin) {
		return UserAccess{}, invalid("the %s role can only be given with cmd/seed", auth.RoleSuperAdmin)
	}
	if err := s.store.ReplaceUserRoles(ctx, userID, codes, actorID); err != nil {
		return UserAccess{}, err
	}
	return s.UserAccess(ctx, userID)
}

// SetUserOverrides makes the user's overrides exactly this list. An empty
// list removes them all, so the user gets only what their roles give.
func (s *Service) SetUserOverrides(ctx context.Context, actorID, userID int64, overrides []Override) (UserAccess, error) {
	clean, err := cleanOverrides(overrides)
	if err != nil {
		return UserAccess{}, err
	}
	if err := s.store.ReplaceUserOverrides(ctx, userID, clean, actorID); err != nil {
		return UserAccess{}, err
	}
	return s.UserAccess(ctx, userID)
}

// editableRole returns notFound for a missing role and a conflict for the
// built-in super_admin role.
func (s *Service) editableRole(ctx context.Context, id int64) error {
	role, err := s.store.GetRole(ctx, id)
	if err != nil {
		return err
	}
	if role.BuiltIn {
		return conflict("the %s role can't be changed or deleted", auth.RoleSuperAdmin)
	}
	return nil
}

func cleanUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if !usernamePattern.MatchString(username) {
		return "", invalid("username must be 3 to 50 lowercase letters, digits, dots, dashes or underscores")
	}
	return username, nil
}

// cleanText trims a required text field and checks its length.
func cleanText(field, value string, maxLen int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalid("%s is required", field)
	}
	if utf8.RuneCountInString(value) > maxLen {
		return "", invalid("%s must be at most %d characters", field, maxLen)
	}
	return value, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalid("name is required")
	}
	if utf8.RuneCountInString(name) > maxRoleNameLen {
		return "", invalid("name must be at most %d characters", maxRoleNameLen)
	}
	return name, nil
}

// cleanOverrides checks each effect and drops exact duplicates. The same
// permission with both allow and deny is an error.
func cleanOverrides(in []Override) ([]Override, error) {
	out := make([]Override, 0, len(in))
	seen := make(map[string]string, len(in))
	for _, o := range in {
		o.Permission = strings.TrimSpace(o.Permission)
		if o.Effect != EffectAllow && o.Effect != EffectDeny {
			return nil, invalid("effect for %q must be %q or %q", o.Permission, EffectAllow, EffectDeny)
		}
		if prev, ok := seen[o.Permission]; ok {
			if prev != o.Effect {
				return nil, invalid("%q is both allowed and denied", o.Permission)
			}
			continue
		}
		seen[o.Permission] = o.Effect
		out = append(out, o)
	}
	return out, nil
}

// unique trims the codes and drops duplicates, keeping the first order.
func unique(codes []string) []string {
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		c = strings.TrimSpace(c)
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}
