import { UserMenu } from "@luminyra/console/user-menu";
import { useTranslation } from "react-i18next";

import { useSession } from "@/context/session";

// NavUser is the header's user menu: who is signed in, at which ward and as
// what.
export function NavUser() {
  const { t } = useTranslation();
  const { me, config, signOut } = useSession();
  const role = [me.admin && t("roles.admin"), me.settings && t("roles.settings")].filter(Boolean).join(t("common.comma")) || t("roles.viewer");
  return <UserMenu who={{ name: me.name || me.id, line: role, details: [role, new URL(config.issuer).host] }} onSignOut={signOut} />;
}
