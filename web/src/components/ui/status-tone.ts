import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Info,
  type LucideIcon,
} from "lucide-react";

/**
 * Shared semantic status tone vocabulary for inline banners and transient
 * toasts. Keeping the icon, icon-color, and live-region role mappings in one
 * place guarantees that a `success` banner and a `success` toast look and
 * announce consistently.
 */
export type StatusTone = "neutral" | "info" | "success" | "warning" | "error";

export const statusToneIcon: Record<StatusTone, LucideIcon> = {
  neutral: Info,
  info: Info,
  success: CheckCircle2,
  warning: AlertTriangle,
  error: AlertCircle,
};

export const statusToneIconColor: Record<StatusTone, string> = {
  neutral: "text-muted-foreground",
  info: "text-info",
  success: "text-success",
  warning: "text-warning",
  error: "text-destructive",
};

/**
 * Tone-tinted surface classes (border + background + text) shared by Banner and
 * Toast so a `success` banner and a `success` toast read identically. The
 * `neutral` entry suits a recessed inline surface; floating surfaces (toasts)
 * override it with an elevated popover background.
 */
export const statusToneSurface: Record<StatusTone, string> = {
  neutral: "border-border bg-muted text-foreground",
  info: "border-info/30 bg-info-bg text-foreground",
  success: "border-success/30 bg-success-bg text-foreground",
  warning: "border-warning/40 bg-warning-bg text-foreground",
  error: "border-destructive/30 bg-destructive/10 text-foreground",
};

/**
 * Default live-region politeness for a tone: an error reflects a failed user
 * intent and warrants `role="alert"` (assertive); everything else is a
 * non-blocking `role="status"` (polite). Callers may override when their tone
 * does not match urgency.
 */
export function statusToneRole(tone: StatusTone): "status" | "alert" {
  return tone === "error" ? "alert" : "status";
}
