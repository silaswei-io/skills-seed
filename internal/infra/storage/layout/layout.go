// Package layout defines the on-disk storage layout under .skills-seed.
package layout

import "path/filepath"

// Layout exposes semantic storage roots for one .skills-seed directory.
type Layout struct {
	seedPath string
}

// New creates a storage layout rooted at seedPath.
func New(seedPath string) Layout {
	return Layout{seedPath: seedPath}
}

// Store returns the persistent store root.
func (l Layout) Store(parts ...string) string {
	return filepath.Join(append([]string{l.seedPath, "store"}, parts...)...)
}

// StoreDocuments returns the persistent human-readable document root.
func (l Layout) StoreDocuments(parts ...string) string {
	return l.Store(append([]string{"documents"}, parts...)...)
}

// Cache returns the rebuildable cache root.
func (l Layout) Cache(parts ...string) string {
	return filepath.Join(append([]string{l.seedPath, "cache"}, parts...)...)
}

// Runtime returns the disposable runtime root.
func (l Layout) Runtime(parts ...string) string {
	return filepath.Join(append([]string{l.seedPath, "runtime"}, parts...)...)
}

// ProjectDB returns the BoltDB path for project pattern data.
func (l Layout) ProjectDB() string {
	return l.Store("project.db")
}

// Config 返回项目初始化配置文件路径。
func (l Layout) Config() string {
	return filepath.Join(l.seedPath, "config.yaml")
}

// ProjectProfile returns the project profile document path.
func (l Layout) ProjectProfile() string {
	return l.StoreDocuments("project-profile.json")
}

// ProjectDocument returns a workspace child project document path.
func (l Layout) ProjectDocument(projectID, name string) string {
	return l.StoreDocuments("projects", projectID, name)
}

// WorkspaceProfile returns the workspace profile document path.
func (l Layout) WorkspaceProfile() string {
	return l.StoreDocuments("workspace-profile.json")
}

// WorkspaceSpec returns the workspace spec document path.
func (l Layout) WorkspaceSpec() string {
	return l.StoreDocuments("workspace-spec.json")
}

// State returns the persistent state document path.
func (l Layout) State() string {
	return l.StoreDocuments("state.json")
}

// SemanticBaseline returns the persistent semantic learning baseline document path.
// It lives under store/documents so runtime cleanups and off-mode local syncs never erase it.
func (l Layout) SemanticBaseline() string {
	return l.StoreDocuments("semantic-baseline.json")
}

// CommandState returns a command-scoped resumable state path.
func (l Layout) CommandState(command string) string {
	return l.Cache("commands", command, "state.json")
}

// RuntimeLogs returns the default runtime log directory.
func (l Layout) RuntimeLogs() string {
	return l.Runtime("logs")
}

// Rules 返回用户权威规则根目录。
func (l Layout) Rules() string {
	return filepath.Join(l.seedPath, "rules")
}

// Workflows 返回用户工作流根目录。
func (l Layout) Workflows() string {
	return filepath.Join(l.seedPath, "workflows")
}

// CommandStates 返回所有可恢复命令状态的缓存根目录。
func (l Layout) CommandStates() string {
	return l.Cache("commands")
}

// NavigationCache 返回 .skills-seed/cache/navigation.json 导航缓存路径。
func (l Layout) NavigationCache() string {
	return l.Cache("navigation.json")
}

// LocalSupplement 返回 .skills-seed/runtime/local-supplement.json 增量模块学习断点状态路径。
func (l Layout) LocalSupplement() string {
	return l.Runtime("local-supplement.json")
}
