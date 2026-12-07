package model

// CoGroupWindowSeconds 同一个集群、同一条检测（同一项自带检测，或同一条告警条件）开立的事件，开立时间彼此相隔不超过这么久算「同时发生」；
// 组成之后，从代表那一起开立起这么久之内再开立的同类事件也加入这一组
const CoGroupWindowSeconds = 120

// CoGroupMinIncidents 同时发生的同类事件至少几起才归成一组（只调查一次、通知合成一条）
const CoGroupMinIncidents = 3
