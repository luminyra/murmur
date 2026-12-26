import type { Product } from "@luminyra/console/console";
import { type ConsoleMutationMeta, createQueryClient } from "@luminyra/console/lib/query";

import { errorAction } from "@/components/raw";
import { ApiError } from "@/lib/api";
import { productArt } from "@/product-art";

declare module "@tanstack/react-query" {
  interface Register {
    mutationMeta: ConsoleMutationMeta;
  }
}

// What this console has of its own, whether it stands alone (main.tsx) or in
// another page (embed.tsx).

export const product: Product = { name: "murmur", ...productArt, errorAction };

export function queryClient(onExpired: () => void) {
  // Who was too late to change a setting has an old one on the page.
  const client = createQueryClient({ onExpired, changedAnyway: (e) => e instanceof ApiError && e.code === "MURMUR_SETTINGS_CHANGED" });
  // What a change sent, such as a key, is forgotten with the form that sent it.
  client.setDefaultOptions({ ...client.getDefaultOptions(), mutations: { gcTime: 0 } });
  return client;
}
