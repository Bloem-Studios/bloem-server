// Lazily loaded audiobook route elements used by ./routes.tsx.
import { lazy } from "react";

import { lazyWithExtraMessages } from "@/i18n/lazy";

// The item page shows Silo's item and collection dialogs, whose text is in the
// lazy-route catalog part, so it waits for that part like Silo's item route.
export const BloemAudiobookItemRoute = lazyWithExtraMessages(
  () => import("./BloemAudiobookItemRoute"),
);
export const BloemAudiobookLibraryRoute = lazy(() => import("./BloemAudiobookLibraryRoute"));
