// Package domain 提供核心领域模型和业务规则
//
// 本包定义了 skills-seed 项目的核心领域对象
//   - Pattern: 代码模式聚合根
//   - Category: 模式分类
//   - Source: 模式来源
//   - FileInfo: 文件信息
//
// 领域对象以稳定数据结构和基础行为为主，应用层策略和默认值不放在这里
package domain

const (
	// ModeProject 表示把初始化根目录作为单个项目处理
	ModeProject = "project"
	// ModeWorkspace 表示把初始化根目录作为包含多个子项目的工作区处理
	ModeWorkspace = "workspace"
)

// PatternStats 表示模式质量指标聚合视图。
type PatternStats struct {
	Pattern Pattern
}

// ==================== 文件 ====================

// Status 文件状态
type Status string

const (
	StatusAdded    Status = "added"
	StatusModified Status = "modified"
	StatusDeleted  Status = "deleted"
)

// FileInfo 文件值对象
type FileInfo struct {
	Path     string // 文件路径
	Content  string // 文件内容
	Language string // 语言类型
	Status   Status // 状态
}

// NewFileInfo 创建文件信息
func NewFileInfo(path, content string) FileInfo {
	return FileInfo{
		Path:     path,
		Content:  content,
		Language: detectLanguage(path),
		Status:   StatusModified,
	}
}

// IsGoFile 是否是 Go 文件
func (f FileInfo) IsGoFile() bool {
	return f.Language == "go"
}

// IsEmpty 是否为空
func (f FileInfo) IsEmpty() bool {
	return f.Content == ""
}

// LineCount 获取行数
func (f FileInfo) LineCount() int {
	count := 0
	for _, ch := range f.Content {
		if ch == '\n' {
			count++
		}
	}
	return count + 1
}

// languageByExtension 记录常见文件扩展名到语言名的稳定映射。
var languageByExtension = map[string]string{
	"go":         "go",
	"js":         "javascript",
	"jsx":        "javascript",
	"ts":         "typescript",
	"tsx":        "typescript",
	"py":         "python",
	"java":       "java",
	"cpp":        "cpp",
	"cc":         "cpp",
	"cxx":        "cpp",
	"c":          "c",
	"rs":         "rust",
	"rb":         "ruby",
	"php":        "php",
	"swift":      "swift",
	"kt":         "kotlin",
	"scala":      "scala",
	"md":         "markdown",
	"yaml":       "yaml",
	"yml":        "yaml",
	"json":       "json",
	"xml":        "xml",
	"sql":        "sql",
	"sh":         "shell",
	"dockerfile": "dockerfile",
	"makefile":   "makefile",
}

// languageByFilename 记录没有常规扩展名但需要识别的文件名。
var languageByFilename = map[string]string{
	"Dockerfile": "dockerfile",
	"Makefile":   "makefile",
	"go.mod":     "go",
	"go.sum":     "go",
}

// detectLanguage 根据文件扩展名检测语言
func detectLanguage(path string) string {
	if len(path) == 0 {
		return ""
	}

	if ext := extensionBeforeSlash(path); ext != "" {
		if language, ok := languageByExtension[ext]; ok {
			return language
		}
		return ext
	}

	if language, ok := languageByFilename[path]; ok {
		return language
	}
	return ""
}

func extensionBeforeSlash(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		switch path[i] {
		case '.':
			if i == len(path)-1 {
				return ""
			}
			return path[i+1:]
		case '/':
			return ""
		}
	}
	return ""
}
