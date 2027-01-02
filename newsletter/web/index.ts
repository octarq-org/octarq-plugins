import { lazy } from "react";
import type { UIPlugin } from "@octarq/plugin-sdk";
import { newsletterI18n } from "./i18n";

const NewsletterPage = lazy(() => import("./pages"));

const newsletterPlugin: UIPlugin = {
  name: "newsletter",
  routes: [
    {
      path: "/newsletter",
      Component: NewsletterPage,
      requiredRole: "admin",
    },
  ],
  i18n: newsletterI18n,
};

export { newsletterI18n };
export default newsletterPlugin;
