/**
 * 叠在一起的浮层（抽屉里开弹窗）按 Esc 只关最上面那一层。
 * 每层打开时登记，关掉时注销；Esc 只交给最后登记的那一层。sticky 的弹窗也登记（挡住下面的层），但自己不响应 Esc。
 */
export interface EscapeStack {
  push: () => number;
  remove: (id: number) => void;
  isTop: (id: number) => boolean;
}

export function createEscapeStack(): EscapeStack {
  const layers: number[] = [];
  let seq = 0;
  return {
    push: () => {
      seq += 1;
      layers.push(seq);
      return seq;
    },
    remove: (id) => {
      const i = layers.indexOf(id);
      if (i >= 0) layers.splice(i, 1);
    },
    isTop: (id) => layers.length > 0 && layers[layers.length - 1] === id,
  };
}

/** 整个页面共用一份 */
export const escapeStack = createEscapeStack();
