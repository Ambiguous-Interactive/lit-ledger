import { useLayoutEffect, useRef, useState } from "react";
import { ApiError, removeBookEPUBAsset } from "@lit-ledger/api-client";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { uploadSessionOptions } from "@/lib/api";

interface RemoveEPUBCopyDialogProps {
  assetId: string;
  label: string;
  authorizationSignal: AbortSignal;
  onCancel: () => void;
  onStoppedWaiting: () => void;
  onRemoved: () => void;
  onUnavailable: () => void;
}

export function RemoveEPUBCopyDialog({
  assetId,
  label,
  authorizationSignal,
  onCancel,
  onStoppedWaiting,
  onRemoved,
  onUnavailable,
}: RemoveEPUBCopyDialogProps) {
  const cancel = useRef<HTMLButtonElement>(null);
  const status = useRef<HTMLParagraphElement>(null);
  const activeRequest = useRef<AbortController>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<"unavailable" | "failed">();

  useLayoutEffect(() => {
    cancel.current?.focus();
    return () => activeRequest.current?.abort();
  }, []);

  useLayoutEffect(() => {
    if (!pending && error && document.activeElement === status.current) {
      cancel.current?.focus();
    }
  }, [pending, error]);

  const dismiss = () => {
    const controller = activeRequest.current;
    if (!controller) {
      onCancel();
      return;
    }
    if (controller.signal.aborted || authorizationSignal.aborted) return;
    controller.abort();
    onStoppedWaiting();
  };

  const remove = async () => {
    if (activeRequest.current || authorizationSignal.aborted) return;
    const controller = new AbortController();
    const signal = AbortSignal.any([authorizationSignal, controller.signal]);
    activeRequest.current = controller;
    status.current?.focus();
    setPending(true);
    setError(undefined);
    try {
      await removeBookEPUBAsset({ assetId }, uploadSessionOptions(signal));
      if (!signal.aborted) onRemoved();
    } catch (cause) {
      if (signal.aborted) return;
      if (cause instanceof ApiError && cause.status === 404) {
        setError("unavailable");
        onUnavailable();
      } else {
        setError("failed");
      }
    } finally {
      activeRequest.current = null;
      if (!signal.aborted) setPending(false);
    }
  };

  return (
    <Dialog open onOpenChange={dismiss}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Remove uploaded EPUB?</DialogTitle>
          <DialogDescription>
            Remove {label} from this library. Readers will lose access to this
            copy. This action cannot be undone.
          </DialogDescription>
        </DialogHeader>
        <p
          ref={status}
          role="status"
          tabIndex={-1}
          className={pending ? "text-sm" : "sr-only"}
        >
          {pending && "Removing EPUB copy…"}
        </p>
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error === "unavailable"
              ? "This EPUB copy is no longer available for removal."
              : "Couldn't remove the EPUB copy. Try again."}
          </p>
        )}
        <DialogFooter>
          <Button ref={cancel} variant="outline" onClick={dismiss}>
            {pending ? "Stop waiting" : "Cancel"}
          </Button>
          <Button
            variant="destructive"
            onClick={remove}
            disabled={pending || error === "unavailable"}
          >
            Remove EPUB
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
