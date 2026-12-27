/**
 * 一个对象在页面上叫什么。整个集群的错误日志只有一份，它的名字是内部的写法：按类型写成话（与通知里的叫法相同），其余照后端给的名字。
 * 直接把 name / subjectName 放进页面的地方都要经过这里（守卫：object-name.test.ts）
 */
export interface NameCopy {
  clusterLogs: string;
}

/** 类型与名字分开给的 */
export const objectName = (type: string, name: string, copy: NameCopy): string => (type === "logs" ? copy.clusterLogs : name);

/** 一起事件的主体 */
export const subjectNameOf = (x: { subjectType: string; subjectName?: string; subject?: string }, copy: NameCopy): string => objectName(x.subjectType, x.subjectName || x.subject || "", copy);
