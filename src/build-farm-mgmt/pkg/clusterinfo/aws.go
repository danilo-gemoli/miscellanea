package clusterinfo

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/ini.v1"
)

var (
	profileAccountPattern = regexp.MustCompile(`(?:^|[^0-9])([0-9]{12})(?:[^0-9]|$)`)
	adminRole             = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:admin|administrator(?:access)?)(?:$|[^a-z0-9])`)
	powerUserRole         = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])power[-_ ]?user(?:access)?(?:$|[^a-z0-9])`)
)

// Role labels are local hints; AWS config does not contain effective IAM permissions.
func roleRank(role string) int {
	switch {
	case adminRole.MatchString(role):
		return 2
	case powerUserRole.MatchString(role):
		return 1
	default:
		return 0
	}
}

type profileMatches struct {
	rank  int
	names []string // only profiles tied for the highest rank
}

// Load the config at most once and only when an AWS cluster needs it. The
// resulting index is read-only and shared by all context workers.
type awsProfiles struct {
	once      sync.Once
	path      string
	byAccount map[string]profileMatches
	err       error
}

func (p *awsProfiles) find(accountID string) (AWSCLI, error) {
	p.once.Do(func() {
		p.path = os.Getenv("AWS_CONFIG_FILE")
		if p.path == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				p.err = fmt.Errorf("find AWS config home directory: %w", err)
				return
			}
			p.path = filepath.Join(home, ".aws", "config")
		}
		p.byAccount, p.err = readAWSProfiles(p.path)
	})
	if p.err != nil {
		return AWSCLI{}, p.err
	}
	names := p.byAccount[accountID].names
	if len(names) == 0 {
		return AWSCLI{}, fmt.Errorf("no AWS CLI profile for account %s in %q", accountID, p.path)
	}
	if len(names) > 1 {
		return AWSCLI{}, fmt.Errorf("ambiguous AWS CLI profiles for account %s in %q: %s", accountID, p.path, strings.Join(names, ", "))
	}
	return AWSCLI{Config: p.path, Profile: names[0]}, nil
}

func readAWSProfiles(configPath string) (map[string]profileMatches, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("read AWS config %q: %w", configPath, err)
	}
	file, err := ini.LoadSources(ini.LoadOptions{
		AllowNestedValues: true, InsensitiveKeys: true,
		IgnoreInlineComment: true, IgnoreContinuation: true,
		ChildSectionDelimiter: "\x00", // Dots in profile names do not imply inheritance.
	}, data)
	if err != nil || len(file.Section(ini.DefaultSection).Keys()) != 0 {
		// INI parse errors can include credentials; do not reproduce their text.
		return nil, fmt.Errorf("parse AWS config %q: invalid INI configuration", configPath)
	}
	profiles := make(map[string]profileMatches)
	for _, section := range file.Sections() {
		name := section.Name()
		if name != "default" {
			if !strings.HasPrefix(name, "profile ") {
				continue
			}
			name = strings.TrimSpace(strings.TrimPrefix(name, "profile "))
		}
		if name == "" {
			continue
		}
		values := section.KeysHash()
		role := strings.TrimSpace(values["sso_role_name"])
		accountID := strings.TrimSpace(values["sso_account_id"])
		if accountID == "" && values["role_arn"] != "" {
			parts := strings.SplitN(strings.TrimSpace(values["role_arn"]), ":", 6)
			if len(parts) == 6 && parts[0] == "arn" && parts[2] == "iam" && strings.HasPrefix(parts[5], "role/") {
				accountID = parts[4]
				role = path.Base(parts[5])
			}
		} else if accountID == "" {
			if match := profileAccountPattern.FindStringSubmatch(name); match != nil {
				accountID = match[1]
			}
		}
		if !accountIDPattern.MatchString(accountID) {
			continue
		}
		if role == "" {
			role = name
			// Farm profile names are <account-name>-<account-id>-<role>.
			if _, suffix, found := strings.Cut(name, accountID+"-"); found && suffix != "" {
				role = suffix
			}
		}
		rank := roleRank(role)
		best := profiles[accountID]
		if rank < best.rank {
			continue
		}
		if rank > best.rank {
			best = profileMatches{rank: rank}
		}
		best.names = append(best.names, name)
		profiles[accountID] = best
	}
	for _, best := range profiles {
		slices.Sort(best.names)
	}
	return profiles, nil
}
