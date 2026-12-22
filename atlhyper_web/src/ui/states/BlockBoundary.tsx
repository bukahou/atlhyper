"use client";

/**
 * 一块画不出来（收到的内容和这一版网页对不上）时只有这一块写「没取到」，别的照常。
 * 内容换了（重取到新的数据、参数变了）就再画一次；换版之后怎么恢复见 hooks/useUnreadableRecovery
 */
import { Component, useEffect, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { reportUnreadable } from "@/lib/unreadable";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

interface Props {
  children: ReactNode;
  /** 外面没有卡片时给：没取到的那一句自带卡片，这是它的版面类名（如 c8） */
  card?: string;
  /** 那一句要换个样子写时给（如每页顶上的一行）；retry 会重取并再画一次 */
  notice?: (retry: () => void) => ReactNode;
}

export class BlockBoundary extends Component<Props, { broken: boolean }> {
  state = { broken: false };

  static getDerivedStateFromError() {
    return { broken: true };
  }

  componentDidUpdate(prev: Props) {
    if (this.state.broken && prev.children !== this.props.children) this.retry();
  }

  retry = () => this.setState({ broken: false });

  render() {
    if (!this.state.broken) return this.props.children;
    const notice = <Unreadable retry={this.retry} notice={this.props.notice} />;
    return this.props.card === undefined ? notice : <section className={`card ${this.props.card}`}>{notice}</section>;
  }
}

/** 「没取到」的那一句；在页面上时算一块画不出来的 */
export function Unreadable({ retry, notice }: { retry: () => void; notice?: Props["notice"] }) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const s = t.ui.states;
  useEffect(() => reportUnreadable(retry), [retry]);
  const again = () => {
    queryClient.removeQueries({ type: "inactive" });
    void queryClient.invalidateQueries();
    retry();
  };
  if (notice) return notice(again);
  return (
    <div className="card-bd">
      <div className="lock">
        <Icon name="alert" />
        <b>{s.loadFailed}</b>
        <span>{s.unreadable}</span>
        <Btn small onClick={again}>{t.ui.common.retry}</Btn>
      </div>
    </div>
  );
}
