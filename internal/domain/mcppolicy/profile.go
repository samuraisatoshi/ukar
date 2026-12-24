package mcppolicy

import (
	"fmt"
	"strings"
)

// ToolProfile is the effective output shaping mode for one tool call.
type ToolProfile string

const (
	ProfileLean   ToolProfile = "lean"
	ProfileLegacy ToolProfile = "legacy"
	ProfileOff    ToolProfile = "off"
)

// ProfileSetting is the configured policy setting, including auto detection.
type ProfileSetting string

const (
	SettingAuto   ProfileSetting = "auto"
	SettingLean   ProfileSetting = "lean"
	SettingLegacy ProfileSetting = "legacy"
	SettingOff    ProfileSetting = "off"
)

// ParseProfile parses UKAR_TOOL_PROFILE and UKAR_TOOL_POLICY values.
func ParseProfile(profileVal, policyVal string) (ProfileSetting, error) {
	if strings.EqualFold(strings.TrimSpace(policyVal), "off") {
		return SettingOff, nil
	}
	raw := strings.ToLower(strings.TrimSpace(profileVal))
	switch raw {
	case "", "auto":
		return SettingAuto, nil
	case "lean":
		return SettingLean, nil
	case "legacy":
		return SettingLegacy, nil
	default:
		return "", fmt.Errorf("UKAR_TOOL_PROFILE=%q is not valid: use lean, legacy or auto (or UKAR_TOOL_POLICY=off)", raw)
	}
}
