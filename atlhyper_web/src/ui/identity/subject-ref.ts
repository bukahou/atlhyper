/** 事件的主体是哪个对象，用来认它的图标（ObjectTile）；写名字仍走 subjectNameOf */
export const subjectRef = (x: { subjectType?: string; subjectNamespace?: string; subjectName?: string }) => ({ kind: x.subjectType, namespace: x.subjectNamespace, name: x.subjectName });
