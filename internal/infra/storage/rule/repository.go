package rule

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimefiles"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
	"gopkg.in/yaml.v3"
)

const (
	ruleDirName      = "rules"
	ruleFileName     = "RULE.md"
	ruleMetaFileName = "metadata.yaml"
)

var ErrNotFound = errors.New("rule not found")

// Repository 把规则保存为 .skills-seed/rules/<id>/。
type Repository struct {
	root string
}

type ruleMetadata struct {
	ID               string   `yaml:"id"`
	Name             string   `yaml:"name"`
	Summary          string   `yaml:"summary,omitempty"`
	RouteTerms       []string `yaml:"route_terms,omitempty"`
	AffectedProjects []string `yaml:"affected_projects,omitempty"`
	Paths            []string `yaml:"paths,omitempty"`
	CreatedAt        string   `yaml:"created_at,omitempty"`
	UpdatedAt        string   `yaml:"updated_at,omitempty"`
}

// NewRepository 创建规则仓储。
func NewRepository(seedPath string) *Repository {
	return &Repository{root: filepath.Join(seedPath, ruleDirName)}
}

// List 读取所有规则。
func (r *Repository) List() ([]domain.Rule, error) {
	if err := r.ensureRootNoSymlink(); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	entries, err := os.ReadDir(r.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	rules := make([]domain.Rule, 0, len(entries))
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlink not allowed in rules directory: %s", entry.Name())
		}
		if !entry.IsDir() {
			continue
		}
		rule, err := r.Get(entry.Name())
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		rules = append(rules, *rule)
	}
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	return rules, nil
}

// Get 读取指定规则。
func (r *Repository) Get(id string) (*domain.Rule, error) {
	id = ruleID(id)
	if id == "" {
		return nil, ErrNotFound
	}
	meta, err := r.readMetadata(id)
	if err != nil {
		return nil, err
	}
	data, err := r.readRegularFile(filepath.Join(r.root, id, ruleFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rule := metadataToRule(meta)
	if rule.ID == "" {
		rule.ID = id
	}
	rule.Content = strings.TrimSpace(string(data))
	return &rule, nil
}

// Save 写入指定规则。
func (r *Repository) Save(rule domain.Rule) error {
	rule.ID = ruleID(rule.ID)
	if rule.ID == "" {
		return fmt.Errorf("rule id is required")
	}
	if strings.TrimSpace(rule.Name) == "" {
		rule.Name = rule.ID
	}
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = time.Now()
	}
	if rule.UpdatedAt.IsZero() {
		rule.UpdatedAt = time.Now()
	}
	content := strings.TrimSpace(rule.Content)
	if content == "" {
		return fmt.Errorf("rule content is required")
	}
	if err := r.ensureRootNoSymlink(); err != nil && !os.IsNotExist(err) {
		return err
	}
	targetDir := filepath.Join(r.root, rule.ID)
	if info, err := os.Lstat(targetDir); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed for rule directory: %s", targetDir)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(r.root, targetDir); err != nil {
		return err
	}
	return fileio.ReplaceDir(targetDir, func(staging string) error {
		meta, err := yaml.Marshal(ruleToMetadata(rule))
		if err != nil {
			return err
		}
		if err := fileio.WriteFileAtomic(filepath.Join(staging, ruleMetaFileName), meta, 0o644); err != nil {
			return err
		}
		return fileio.WriteFileAtomic(filepath.Join(staging, ruleFileName), []byte(content+"\n"), 0o644)
	})
}

// Delete 删除指定规则目录。
func (r *Repository) Delete(id string) error {
	id = ruleID(id)
	if id == "" {
		return ErrNotFound
	}
	if _, err := r.Get(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(r.root, id))
}

func (r *Repository) readMetadata(id string) (ruleMetadata, error) {
	data, err := r.readRegularFile(filepath.Join(r.root, id, ruleMetaFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return ruleMetadata{}, ErrNotFound
		}
		return ruleMetadata{}, err
	}
	var meta ruleMetadata
	if err := yaml.Unmarshal(data, &meta); err != nil {
		return ruleMetadata{}, err
	}
	meta.ID = ruleID(meta.ID)
	return meta, nil
}

func (r *Repository) ensureRootNoSymlink() error {
	info, err := os.Lstat(r.root)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed for rules root: %s", r.root)
	}
	return nil
}

func (r *Repository) readRegularFile(target string) ([]byte, error) {
	if err := r.ensureRootNoSymlink(); err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(r.root, target)
	if err != nil {
		return nil, err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("rule path %q escapes repository root %q", target, r.root)
	}
	cur := r.root
	parts := strings.Split(rel, string(filepath.Separator))
	var finalInfo os.FileInfo
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlink not allowed in rule storage: %s", cur)
		}
		finalInfo = info
	}
	if finalInfo == nil || !finalInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("rule path %q is not a regular file", target)
	}
	canonical, err := projectpath.CanonicalWithinRoot(r.root, target)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(canonical)
}

func ruleToMetadata(rule domain.Rule) ruleMetadata {
	return ruleMetadata{
		ID:               rule.ID,
		Name:             strings.TrimSpace(rule.Name),
		Summary:          strings.TrimSpace(rule.Summary),
		RouteTerms:       stringx.UniqueNonBlank(rule.RouteTerms),
		AffectedProjects: stringx.UniqueNonBlank(rule.AffectedProjects),
		Paths:            stringx.UniqueNonBlank(rule.Paths),
		CreatedAt:        formatTime(rule.CreatedAt),
		UpdatedAt:        formatTime(rule.UpdatedAt),
	}
}

func metadataToRule(meta ruleMetadata) domain.Rule {
	return domain.Rule{
		ID:               ruleID(meta.ID),
		Name:             strings.TrimSpace(meta.Name),
		Summary:          strings.TrimSpace(meta.Summary),
		RouteTerms:       stringx.UniqueNonBlank(meta.RouteTerms),
		AffectedProjects: stringx.UniqueNonBlank(meta.AffectedProjects),
		Paths:            stringx.UniqueNonBlank(meta.Paths),
		CreatedAt:        parseTime(meta.CreatedAt),
		UpdatedAt:        parseTime(meta.UpdatedAt),
	}
}

func ruleID(value string) string { return runtimefiles.SafePart(value, "") }

func parseTime(value string) time.Time {
	t, _ := time.Parse(time.RFC3339, value)
	return t
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}
