import { Panel, BarList, useTranslation, useOverviewData } from "@octarq/plugin-sdk";
import type { StatKV } from "../api";

export default function DevicesPanelWidget() {
  const o = useOverviewData();
  const { t } = useTranslation();

  if (!o || o.devices === undefined) return null;

  const devices = (o.devices as StatKV[] | undefined) ?? [];

  return (
    <Panel title={`${t("links.devices")}`}>
      <BarList rows={devices} />
    </Panel>
  );
}
