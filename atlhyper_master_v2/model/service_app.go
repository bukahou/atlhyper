package model

// ServiceApp 服务清单上的一块：一个应用在一组环境里的服务。只有一个服务的应用不各占一块，合成一块（Singles）
type ServiceApp struct {
	// App 应用名；说不出是哪个应用、或几个应用合成的那一块为空串
	App     string `json:"app"`
	Outside bool   `json:"outside"`
	// EnvGroup 哪一组环境；Environments 里面的服务写的环境名（空串 = 没有写），不止一个时每行要写上自己的
	EnvGroup     string   `json:"envGroup"`
	Environments []string `json:"environments"`
	// Namespaces 里面的服务在哪几个命名空间，不止一个时每行要写上自己的
	Namespaces []string `json:"namespaces"`
	// Singles 几个只有一个服务的应用合在一起的：没有合计，每行要写上是哪一组环境
	Singles bool `json:"singles"`
	// Tone 最要紧的那个服务的颜色；Troubled 状态不正常的几个，Unknown 还说不准的几个
	Tone     Tone `json:"tone"`
	Troubled int  `json:"troubled"`
	Unknown  int  `json:"unknown"`
	// Total 整个应用的数；合成的那一块为 null
	Total *ServiceAppTotal `json:"total"`
	// Services 有问题的在前（与 ServiceListView.Items 的先后一样）
	Services []ServiceRow `json:"services"`
}

// ServiceAppTotal 一个应用的数：只算从外面进来的请求，同一个应用里互相调用的不重复算（与总览的应用同一个算法）
type ServiceAppTotal struct {
	RPS float64 `json:"rps"`
	// ErrorPct 外面进来的请求失败了百分之几；P95Ms 几个服务都收外面的时取最慢的那个
	ErrorPct float64 `json:"errorPct"`
	P95Ms    float64 `json:"p95Ms"`
	// Entries 收外面请求的是哪几个服务（完整名字）
	Entries []string `json:"entries"`
	// Series 每秒请求的曲线，每点多长见 ServiceListView.SeriesStepSeconds；没有时为空数组
	Series []float64 `json:"series"`
}
