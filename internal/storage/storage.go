package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// StackState represents persisted region state for a single IP stack.
type StackState struct {
	Country   *string `json:"country"`
	IP        *string `json:"ip"`
	UpdatedAt *string `json:"updated_at"`
}

// RegionState represents dual-stack persisted state.
type RegionState struct {
	IPv4     StackState `json:"ipv4"`
	IPv6     StackState `json:"ipv6"`
	Hostname *string    `json:"hostname"`
}

// StrPtr returns a pointer to s, or nil if s is empty.
func StrPtr(s string) *string {
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}

// StrVal safely dereferences a string pointer, returning "" if nil.
func StrVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Country returns the legacy IPv4 country code for compatibility.
func (r *RegionState) Country() string {
	return StrVal(r.IPv4.Country)
}

// StateManager handles atomic JSON state persistence and legacy migrations.
type StateManager struct {
	StateFile string
}

// NewStateManager creates a StateManager targeting the given state file path.
func NewStateManager(stateFile string) *StateManager {
	absPath, err := filepath.Abs(stateFile)
	if err != nil {
		absPath = stateFile
	}
	return &StateManager{StateFile: absPath}
}

// Load reads state from StateFile, falling back to legacy single-stack JSON or .txt format.
// Returns nil if no valid state exists.
func (m *StateManager) Load() *RegionState {
	targetPath := m.StateFile
	if _, err := os.Stat(targetPath); os.IsNotExist(err) {
		ext := filepath.Ext(targetPath)
		legacyTxt := strings.TrimSuffix(targetPath, ext) + ".txt"
		if _, err := os.Stat(legacyTxt); err == nil {
			targetPath = legacyTxt
		} else {
			return nil
		}
	}

	rawBytes, err := os.ReadFile(targetPath)
	if err != nil {
		fmt.Printf("[!] 读取状态文件失败 (%s): %v\n", targetPath, err)
		return nil
	}

	content := strings.TrimSpace(string(rawBytes))
	if content == "" {
		return nil
	}

	// 1. Try parsing as JSON object
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &rawMap); err == nil && rawMap != nil {
		_, hasV4 := rawMap["ipv4"]
		_, hasV6 := rawMap["ipv6"]
		if hasV4 || hasV6 {
			var state RegionState
			if err := json.Unmarshal([]byte(content), &state); err == nil {
				return &state
			}
		}

		// Legacy single-stack JSON migration
		var legacy struct {
			Country   *string `json:"country"`
			IP        *string `json:"ip"`
			UpdatedAt *string `json:"updated_at"`
			Hostname  *string `json:"hostname"`
		}
		if err := json.Unmarshal([]byte(content), &legacy); err == nil {
			return &RegionState{
				IPv4: StackState{
					Country:   legacy.Country,
					IP:        legacy.IP,
					UpdatedAt: legacy.UpdatedAt,
				},
				IPv6:     StackState{},
				Hostname: legacy.Hostname,
			}
		}
	}

	// 2. Fallback: plain 2-letter country code (e.g. "US")
	firstLine := strings.TrimSpace(strings.Split(content, "\n")[0])
	cleanCountry := strings.ToUpper(firstLine)
	if len(cleanCountry) == 2 && isASCIIAlpha(cleanCountry) {
		return &RegionState{
			IPv4: StackState{Country: StrPtr(cleanCountry)},
			IPv6: StackState{},
		}
	}

	return nil
}

// Save atomically persists RegionState to StateFile using a temporary file and rename.
func (m *StateManager) Save(state *RegionState) bool {
	if state == nil {
		return false
	}

	stateDir := filepath.Dir(m.StateFile)
	if stateDir != "" && stateDir != "." {
		if err := os.MkdirAll(stateDir, 0o755); err != nil {
			fmt.Printf("[!] 创建状态目录失败: %v\n", err)
			return false
		}
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		fmt.Printf("[!] 序列化状态失败: %v\n", err)
		return false
	}
	data = append(data, '\n')

	tmpFile := fmt.Sprintf("%s.tmp.%d", m.StateFile, os.Getpid())
	f, err := os.OpenFile(tmpFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Printf("[!] 保存状态文件失败: %v\n", err)
		return false
	}

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpFile)
		fmt.Printf("[!] 保存状态文件失败: %v\n", err)
		return false
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpFile)
		fmt.Printf("[!] 保存状态文件失败: %v\n", err)
		return false
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpFile)
		fmt.Printf("[!] 保存状态文件失败: %v\n", err)
		return false
	}

	if err := os.Rename(tmpFile, m.StateFile); err != nil {
		_ = os.Remove(tmpFile)
		fmt.Printf("[!] 保存状态文件失败: %v\n", err)
		return false
	}

	return true
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
	}
	return len(s) > 0
}
