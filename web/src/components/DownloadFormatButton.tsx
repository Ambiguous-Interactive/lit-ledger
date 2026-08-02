import { useState } from "react";
import { Download } from "lucide-react";

import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { downloadMediaFile } from "@/lib/authed-media";

interface DownloadFormatButtonProps {
  bookId: number;
  format: string;
  /** Used to name the saved file when the response carries no filename. */
  bookTitle: string;
}

/**
 * Downloads one of a book's format files.
 *
 * Not an `<a href>`: the download endpoint requires a bearer session, and a
 * browser-issued navigation cannot carry the `Authorization` header, so the
 * link form always 401s. The bytes are fetched through the authenticated path
 * and saved from a blob instead.
 */
export function DownloadFormatButton({
  bookId,
  format,
  bookTitle,
}: DownloadFormatButtonProps) {
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);

  const handleDownload = async () => {
    setPending(true);
    setFailed(false);
    try {
      await downloadMediaFile(
        `/api/books/${bookId}/formats/${format}/download`,
        `${bookTitle}.${format}`,
      );
    } catch {
      setFailed(true);
    } finally {
      setPending(false);
    }
  };

  return (
    <div className="flex flex-col items-end gap-2">
      <Button
        variant="outline"
        size="sm"
        onClick={handleDownload}
        disabled={pending}
        aria-label={`Download ${format}`}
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
