# グラフ編集コンテキスト 入出力整理

ドメイン定義: graph_authoring_domain.md
デプロイ単位: graph_authoring_spec.md
対象外: 観測点グラフ紐づけの WebRTC 映像確認

## ドメインイベント↔RPC 対応

| ドメインイベント | 対応 RPC |
|---|---|
| GraphCreated | GraphAuthoringService.SaveGraph（初回の一括登録） |
| GraphSaved | GraphAuthoringService.SaveGraph |
| ObservationPointMappedToGraph | GraphAuthoringService.MapObservationPoint |
| ObservationPointUnmappedFromGraph | GraphAuthoringService.UnmapObservationPoint |
| QrLocationChanged | GraphAuthoringService.AddQrLocation／UpdateQrLocation／RemoveQrLocation |
| GuideMapLayoutSaved | GraphAuthoringService.SaveGuideMapLayout |
| GraphRevisionPublished | GraphAuthoringService.PublishRevision |

## 他コンテキストとの接点

| 接点 | RPC |
|---|---|
| グラフの供給（観測が消費し Flow／Line へ受け渡し） | GraphSupplyService.GetCurrentRevision → `tolo.kernel.v1.Graph`（shared_kernel_context.md） |
| 観測点とグラフ要素の対応の供給 | GraphSupplyService.GetObservationPointMappings（指定した版の紐づけを返す。観測は GetCurrentRevision で得た版を指定する） |
| 表示名の供給（ゲスト向け表示の組み立て用） | GraphSupplyService.GetDisplayNames（Guest Service が消費。ゲストコンテキスト） |
| 設計時ゲート指定の供給 | GraphSupplyService.GetGatePoints（現在の版のゲート指定。観測が消費し GateState の初期構築に使用。局所行列誘導コンテキスト） |
| QR 設置箇所の供給 | GraphSupplyService.GetQrLocations（指定した版の QR 設置箇所を返す。Guest Service が消費し発行 URL を生成。ゲストコンテキスト。観測も消費し QR 方式の観測点として読み替える。観測コンテキスト） |
| 案内マップレイアウトの供給（Guest Service が案内マップに使用） | GraphSupplyService.GetGuideMapLayout（指定した版の案内マップレイアウトと、参照するポイントとグループのラベルを返す） |
| 管理 UI とのグラフ文書の受け渡し | GraphAuthoringService.SaveGraph（一括登録）／GetGraph（グラフ文書・下書きの紐づけと QR 設置箇所と案内マップレイアウト・版情報） |
| 案内マップエディタとの案内マップレイアウトの受け渡し | GraphAuthoringService.SaveGuideMapLayout（保存）／GetGraph（下書きの復元） |
| スタッフアプリへの会場図の受け渡し | GraphAuthoringService.GetPublishedGraph（現在の版のポイント・ルート・表示名・ゲート指定に、最新のレイアウトを重ねた文書。ADR-0166） |
| イベント識別子の参照整合 | TenantService.GetEvent（テナントコンテキスト） |

供給系の応答の形は、公開済みのグラフ版から消費者ごとに最適化して導出する形を基本とする（編集都合のレイアウト・ラベルを最適化向けへ持ち込まない。レイアウトは版に含めず、下流のサービスへ供給しない）。観測点紐づけと QR 設置箇所、案内マップレイアウトは版に含め、版を指定して供給する。共有カーネル Graph の供給を除き、具体形は実装フェーズで確定する。
