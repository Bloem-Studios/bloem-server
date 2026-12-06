/* eslint-disable react-refresh/only-export-components -- Preserve the original module exports at this adapter boundary. */
import type { ComponentProps, ReactNode } from "react";
import Original from "../../../pages/ItemDetail/components/ActionBar";
import { useBloemT } from "@/bloem/i18n";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { usePreviewMode } from "../usePreviewMode";
import { itemCtaLabel } from "../wording";
import type { FileVersion } from "@/api/types";
export * from "../../../pages/ItemDetail/components/ActionBar";
function MetadataPopover({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="bg-muted hover:bg-muted/80 inline-flex min-h-11 cursor-pointer items-center rounded-full px-4 py-2 text-sm sm:min-h-9"
        >
          {label}
        </button>
      </PopoverTrigger>
      <PopoverContent
        collisionPadding={16}
        className="max-h-[70dvh] w-72 max-w-[calc(100vw-2rem)] overflow-y-auto p-4 shadow-lg"
      >
        {children}
      </PopoverContent>
    </Popover>
  );
}
function TechnicalMetadata({
  versions,
  selected,
}: {
  versions: FileVersion[];
  selected?: FileVersion | null;
}) {
  const bt = useBloemT();
  const version = selected ?? versions[0];
  return (
    <div className="flex flex-wrap gap-2">
      {versions.length > 0 && (
        <MetadataPopover label={bt("bloem.preview.metadata.version")}>
          <ul className="space-y-2">
            {versions.map((value, index) => (
              <li key={value.file_id ?? index}>
                {[value.resolution, value.codec_video, value.hdr ? "HDR" : "", value.container]
                  .filter(Boolean)
                  .join(" · ") || bt("bloem.preview.metadata.versionNumber", { number: index + 1 })}
              </li>
            ))}
          </ul>
        </MetadataPopover>
      )}
      {Boolean(version?.audio_tracks?.length) && (
        <MetadataPopover label={bt("bloem.preview.metadata.audio")}>
          <ul className="space-y-2">
            {version?.audio_tracks?.map((track, index) => (
              <li key={index}>
                {[track.language, track.codec, track.title].filter(Boolean).join(" · ") ||
                  bt("bloem.preview.metadata.audioNumber", { number: index + 1 })}
              </li>
            ))}
          </ul>
        </MetadataPopover>
      )}
      {Boolean(version?.subtitle_tracks?.length) && (
        <MetadataPopover label={bt("bloem.preview.metadata.subtitles")}>
          <ul className="space-y-2">
            {version?.subtitle_tracks?.map((track, index) => (
              <li key={index}>
                {[track.language, track.title].filter(Boolean).join(" · ") ||
                  bt("bloem.preview.metadata.subtitleNumber", { number: index + 1 })}
              </li>
            ))}
          </ul>
        </MetadataPopover>
      )}
    </div>
  );
}
export default function ActionBar(props: ComponentProps<typeof Original>) {
  return usePreviewMode().active ? <PreviewActionBar {...props} /> : <Original {...props} />;
}
function PreviewActionBar(props: ComponentProps<typeof Original>) {
  // The subscribe label comes from plain code; this re-renders it on a language change.
  useBloemT();
  const mode = usePreviewMode();
  return (
    <div className="space-y-3">
      <Original
        contentId={props.contentId}
        itemTitle={props.itemTitle}
        compactMobile={props.compactMobile}
        canAddToCollection={false}
        links={props.links}
        primaryAction={
          // Free play keeps the title's own Play.
          mode.freePlay
            ? props.primaryAction
            : {
                label: itemCtaLabel(mode.presentation, "watch"),
                onClick: () => mode.requestSubscription(props.contentId),
              }
        }
      />
      <TechnicalMetadata versions={props.versions ?? []} selected={props.selectedVersion} />
    </div>
  );
}
