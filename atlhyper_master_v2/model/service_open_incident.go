package model

// ServiceOpenIncident 服务的状态：源头落在它身上的事件还没好，眼下的风险分却已经不高，不写成正常
const ServiceOpenIncident = "open_incident"

// ServiceReleaseWorse 服务的状态：最近一次发布之后变慢了或错误变多了、现在还没好，风险分却没到要提醒的程度，不写成正常
const ServiceReleaseWorse = "release_worse"
