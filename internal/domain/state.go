package domain

// RuntimeState 保存开始学习或生成后不可再变更的初始化决策
type RuntimeState struct {
	Mode            string `json:"mode"`
	ModeLocked      bool   `json:"mode_locked"`
	Learned         bool   `json:"learned"`
	SkillsGenerated bool   `json:"skills_generated"`
	UpdatedAt       string `json:"updated_at"`
}

// LearnCurrentSummary 描述 learn current 的用户可读运行摘要。
type LearnCurrentSummary struct {
	NavigationUpdated     bool // 本地导航变化不表示业务语义已学习。
	PendingFiles          int  // 本地候选中尚未完成语义判断的文件数，不等于已确认存在的业务问题数。
	ChangedFiles          int
	DeletedFiles          int
	SkippedFiles          int
	PatternsFound         int
	PatternsSaved         int
	PatternsRetired       int
	PatternsDropped       int
	DropReasons           []string
	FilteredDeadModules   int // 前置去死/孤立资源筛查过滤的死模块/孤立目录数。
	FilteredDeadFiles     int // 前置去死/孤立资源筛查过滤的文件总数。
	QualityRetries        int // 触发质量红线定向自愈重跑的批次数（每批最多 1 次）。
	QualityRetryRecovered int // 经定向自愈重跑后通过质量门禁的批次数。
	Projects              int
	ChangedProjects       int
	WorkspaceChanged      bool
	NoFileChanges         bool
}

// LearnCurrentResult 描述 learn current 的运行结果。
type LearnCurrentResult struct {
	Summary LearnCurrentSummary
}
