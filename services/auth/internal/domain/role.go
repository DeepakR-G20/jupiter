package domain

import "fmt"

// Role represents a user role in the Jupiter trading platform.
type Role string

const (
	RoleUnspecified Role = ""
	RoleTrader      Role = "trader"
	RoleRiskManager Role = "risk_manager"
	RoleOps         Role = "ops"
	RoleAdmin       Role = "admin"
	RoleQuant       Role = "quant"
)

// AllRoles returns all valid roles.
func AllRoles() []Role {
	return []Role{
		RoleTrader,
		RoleRiskManager,
		RoleOps,
		RoleAdmin,
		RoleQuant,
	}
}

// ValidateRole checks whether the role is a valid, known role.
func ValidateRole(r Role) error {
	switch r {
	case RoleTrader, RoleRiskManager, RoleOps, RoleAdmin, RoleQuant:
		return nil
	default:
		return fmt.Errorf("invalid role: %q", r)
	}
}

// String returns the string representation of a Role.
func (r Role) String() string {
	return string(r)
}

// ParseRole converts a string to a Role, returning an error if invalid.
func ParseRole(s string) (Role, error) {
	r := Role(s)
	if err := ValidateRole(r); err != nil {
		return RoleUnspecified, err
	}
	return r, nil
}

// RoleFromProtoEnum maps proto enum integer values to domain roles.
// This mirrors jupiter.common.v1.UserRole:
//
//	0 = UNSPECIFIED, 1 = TRADER, 2 = RISK_MANAGER, 3 = OPS, 4 = ADMIN, 5 = QUANT
func RoleFromProtoEnum(v int32) (Role, error) {
	switch v {
	case 0:
		return RoleUnspecified, nil
	case 1:
		return RoleTrader, nil
	case 2:
		return RoleRiskManager, nil
	case 3:
		return RoleOps, nil
	case 4:
		return RoleAdmin, nil
	case 5:
		return RoleQuant, nil
	default:
		return RoleUnspecified, fmt.Errorf("unknown proto role enum value: %d", v)
	}
}

// ProtoEnumValue returns the proto enum integer value for a Role.
func (r Role) ProtoEnumValue() int32 {
	switch r {
	case RoleTrader:
		return 1
	case RoleRiskManager:
		return 2
	case RoleOps:
		return 3
	case RoleAdmin:
		return 4
	case RoleQuant:
		return 5
	default:
		return 0
	}
}
