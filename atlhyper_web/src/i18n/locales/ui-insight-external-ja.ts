/** 结论里说「从外面探测」的句子（故障链外部一环的证据与为什么），中文在 ui-insight-external-zh.ts */
export const externalCodesJa = {
  "why.external_reachable": "この間、外部からのプローブ {count} 回はすべて開けました。外部は除外：外からのアクセスは通っています。",
  "why.external_unverified": "この間、外部からは毎回応答がありましたが、{count} 回は 4xx でした。この入口には確認用のパスが設定されておらず、既定で開くトップページが成功したことも一度もないため、正常かどうかはわかりません。除外できるのは「つながらない」ことだけです。",
  "why.external_no_data": "この間、このドメインのプローブ結果がないため、外部は判断できません。",
  "why.external_first": "外部プローブが先に検知しました：クラスタ内で最初に問題が出た段（発生源）より {leadSeconds} 早く開けなくなっています。外から見た症状であり、チェーンの段ではありません。クラスタ内で最初に問題が出たのは発生源のままです。",
  "evidence.probe_attempts": "直近の外部プローブ",
  "evidence.probe_window": "インシデントの間に {count} 回プローブし、{failed} 回開けませんでした",
  "evidence.probe_window_unverified": "インシデントの間に {count} 回プローブし、{failed} 回開けませんでした。{unverified} 回は応答がありましたが、正常かどうかはわかりません",
  "evidence.probe_unverified": "応答はありましたが、{path} は {status} を返しました。正常かどうかはわかりません（確認用のパスが未設定）",
  "evidence.probe_ok": "開けました（ステータスコード {status}）",
  "evidence.probe_bad_status": "応答はありましたが、ステータスコード {status} は開けた扱いになりません",
  "evidence.probe_error": "開けませんでした：{errorType}",
  "evidence.probe_dns": "名前解決",
  "evidence.cert_plain_http": "証明書はありません（この入口は http のみ）",
  "evidence.probe_phases": "直近の所要時間の内訳",
};
