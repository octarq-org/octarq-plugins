import { Panel, BarList, useTranslation, useOverviewData } from "@octarq/plugin-sdk";
import type { StatKV } from "../api";

export default function TopCitiesPanelWidget() {
  const o = useOverviewData();
  const { t } = useTranslation();

  if (!o || o.cities === undefined) return null;

  const cities = (o.cities as StatKV[] | undefined) ?? [];
  const hasClicksInWindow = ((o.clicks30d as number | undefined) ?? 0) > 0;

  return (
    <Panel title={`${t("links.topCities")}`}>
      <BarList rows={cities} empty={
        hasClicksInWindow ? (
          <span>
            {t("links.noGeoData")}{" "}
            <a href="/admin/help" className="text-accent-fg hover:underline">
              {t("links.noGeoDataHelp")}
            </a>
          </span>
        ) : (
          t("links.noClickData")
        )
      } />
    </Panel>
  );
}
