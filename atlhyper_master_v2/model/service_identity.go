package model

// ServiceIdentityView 页面上认得出一个服务是谁：图标里的字母、颜色、短名字、是哪个应用、哪个环境。
// 各页按（命名空间，名字，环境）查这一份，⛔ 页面不拆名字、不分颜色
type ServiceIdentityView struct {
	Namespace string `json:"namespace"`
	// Name 完整名字（鼠标停上去看的）
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// App 是哪个应用（命名空间去掉环境的那一截）；说不出来时为空串
	App string `json:"app"`
	// Outside 跑在不在 K8s 里的机器上：与集群里同名的应用是两个
	Outside bool   `json:"outside"`
	Short   string `json:"short"`
	// Shared 短名字在同一组环境的别的应用里也有：旁边要写上应用名
	Shared bool `json:"shared"`
	// Initial 图标里的字
	Initial string `json:"initial"`
	// Color 第几种颜色（1–7）；0 = 灰：没有同伴的、七种用完了的、没有链路数据的
	Color int `json:"color"`
	// EnvGroup 属于哪一组环境（apm.EnvGroupOf）；Unlabeled 有链路数据、但没有写环境
	EnvGroup  string `json:"envGroup"`
	Unlabeled bool   `json:"unlabeled"`
}

// EnvironmentGroupView 页面最上面那一排里的一组环境
type EnvironmentGroupView struct {
	Group string `json:"group"`
	// Names 这一组里见过的环境名（空串 = 没有写环境的），从带着环境名的链接打开时按它认是哪一组
	Names    []string `json:"names"`
	Services int      `json:"services"`
	// OpenIncidents 这一组里没好的事件有几起
	OpenIncidents int `json:"openIncidents"`
}

// ServiceDirectoryView 这个集群里见过的服务与环境
type ServiceDirectoryView struct {
	Services []ServiceIdentityView `json:"services"`
	// Environments 正式的在最前，其余按服务多少排；只列有链路数据的服务用到的
	Environments []EnvironmentGroupView `json:"environments"`
	// Production 正式环境那一组的键
	Production string `json:"production"`
}
