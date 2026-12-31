import { lazy } from "react";
import type { UIPlugin } from "@octarq/plugin-sdk";
import { llmgatewayI18n } from "./i18n";

export const llmgatewayPlugin: UIPlugin = {
  name: "llmgateway",
  routes: [{ path: "/settings/gateway", Component: lazy(() => import("./GatewaySettings")) }],
  i18n: llmgatewayI18n,
};

export default llmgatewayPlugin;
