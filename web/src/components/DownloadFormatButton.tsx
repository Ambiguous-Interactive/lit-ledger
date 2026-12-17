import { useLayoutEffect, useRef, useState } from "react";
import { Download } from "lucide-react";

import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { downloadMediaFile } from "@/lib/authed-media";

type DownloadFormatButtonProps = {
  /** Used to name the saved file when the response carries no filename. */
  bookTitle: string;
} & (
  | { bookId: number; format: string }
  | { assetId: string; copyNumber?: number; authorizationSignal: AbortSignal }
);

/**
 * Downloads one of a book's format files.
 *
 * Not an `<a href>`: the download endpoint requires a bearer session, and a
 * browser-issued navigation cannot carry the `Authorization` header, so the
 * link form always 401s. The bytes are fetched through the authenticated path
 * and saved from a blob instead.
 */
export function DownloadFormatButton(props: DownloadFormatButtonProps) {
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);
  const activeDownload = useRef<AbortController | null>(null);
  useLayoutEffect(
    () => () => {
      const controller = activeDownload.current;
      activeDownload.current = null;
      controller?.abort();
    },
    [],
  );
  const localAsset = "assetId" in props;
  const format = localAsset ? "epub" : props.format;
  const path = localAsset
    ? `/api/book-epub-asset-download?${new URLSearchParams({ assetId: props.assetId })}`
    : `/api/books/${props.bookId}/formats/${format}/download`;
  const copySuffix =
    localAsset && props.copyNumber ? ` copy ${props.copyNumber}` : "";
  const label = localAsset
    ? `Download uploaded EPUB${copySuffix}`
    : `Download ${format}`;

  const handleDownload = async () => {
    const controller = new AbortController();
    const signal = localAsset
      ? AbortSignal.any([controller.signal, props.authorizationSignal])
      : undefined;
    activeDownload.current?.abort();
    activeDownload.current = controller;
    setPending(true);
    setFailed(false);
    try {
      await downloadMediaFile(path, `${props.bookTitle}.${format}`, signal);
    } catch {
      if (activeDownload.current === controller && !signal?.aborted) {
        setFailed(true);
      }
    } finally {
      if (activeDownload.current === controller) {
        activeDownload.current = null;
        setPending(false);
      }
    }
  };

  return (
    <div className="flex flex-col items-end gap-2">
      <Button
        variant="outline"
        size="sm"
        onClick={handleDownload}
        disabled={pending}
        aria-label={label}
      >
        <Download className="h-4 w-4" />
        {pending ? "Downloading…" : "Download"}
      </Button>
      {failed && (
        <Banner tone="error" className="w-full">
          Could not download this file. It may no longer be available on the
          server.
        </Banner>
      )}
    </div>
  );
}
