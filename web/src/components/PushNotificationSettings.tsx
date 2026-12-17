import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getVAPIDPublicKey,
  subscribePush,
  unsubscribePush,
  testPush,
  getPushSubscriptions,
} from "../lib/api";
import { Button } from "@/components/ui/button";

// urlBase64ToUint8Array converts a base64url-encoded string to a Uint8Array,
// which is required by the PushManager.subscribe() applicationServerKey option.
function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = "=".repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, "+").replace(/_/g, "/");
  const rawData = window.atob(base64);
  const outputArray = new Uint8Array(rawData.length);
  for (let i = 0; i < rawData.length; i++) {
    outputArray[i] = rawData.charCodeAt(i);
  }
  return outputArray;
}

export default function PushNotificationSettings() {
  const queryClient = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const [isSubscribing, setIsSubscribing] = useState(false);

  const { data: subscriptions } = useQuery({
    queryKey: ["pushSubscriptions"],
    queryFn: getPushSubscriptions,
  });

  const isSubscribed = (subscriptions?.data.length ?? 0) > 0;

  const subscribeMutation = useMutation({
    mutationFn: async () => {
      setError(null);
      setIsSubscribing(true);

      if (!("serviceWorker" in navigator) || !("PushManager" in window)) {
        throw new Error("Push notifications are not supported in this browser");
      }

      const permission = await Notification.requestPermission();
      if (permission !== "granted") {
        throw new Error("Notification permission denied");
      }

      // Register service worker
      const registration = await navigator.serviceWorker.register("/sw.js");
      await navigator.serviceWorker.ready;

      // Get VAPID key
      const { publicKey } = await getVAPIDPublicKey();
      const applicationServerKey = urlBase64ToUint8Array(publicKey);

      // Subscribe to push
      const pushSubscription = await registration.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey,
      });

      const json = pushSubscription.toJSON();
      if (!json.endpoint || !json.keys?.p256dh || !json.keys.auth) {
        throw new Error("Invalid push subscription");
      }

      // Send subscription to backend
      await subscribePush({
        endpoint: json.endpoint,
        keyP256dh: json.keys.p256dh,
        keyAuth: json.keys.auth,
      });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["pushSubscriptions"] });
      setIsSubscribing(false);
    },
    onError: (err: Error) => {
      setError(err.message);
      setIsSubscribing(false);
    },
  });

  const unsubscribeMutation = useMutation({
    mutationFn: async () => {
      setError(null);
      const registration = await navigator.serviceWorker.getRegistration();
      if (registration) {
        const subscription = await registration.pushManager.getSubscription();
        if (subscription) {
          await unsubscribePush(subscription.endpoint);
          await subscription.unsubscribe();
        }
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["pushSubscriptions"] });
    },
    onError: (err: Error) => {
      setError(err.message);
    },
  });

  const testMutation = useMutation({
    mutationFn: testPush,
    onError: (err: Error) => {
      setError(err.message);
    },
  });

  const pushSupported = "serviceWorker" in navigator && "PushManager" in window;

  return (
    <div className="rounded-lg border border-border bg-card p-4">
      <h3 className="mb-3 text-lg font-semibold text-foreground">
        Push Notifications
      </h3>

      {!pushSupported && (
        <p className="text-sm text-muted-foreground">
          Push notifications are not supported in this browser.
        </p>
      )}

      {pushSupported && (
        <div className="space-y-3">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-sm font-medium text-foreground">
                Browser Push Notifications
              </p>
              <p className="text-xs text-muted-foreground">
                {isSubscribed
                  ? `Subscribed (${subscriptions?.data.length ?? 0} device${(subscriptions?.data.length ?? 0) !== 1 ? "s" : ""})`
                  : "Not subscribed"}
              </p>
            </div>
            <Button
              variant={isSubscribed ? "destructive" : "default"}
              size="sm"
              onClick={() =>
                isSubscribed
                  ? unsubscribeMutation.mutate()
                  : subscribeMutation.mutate()
              }
              disabled={
                isSubscribing ||
                subscribeMutation.isPending ||
                unsubscribeMutation.isPending
              }
            >
              {subscribeMutation.isPending || isSubscribing
                ? "Subscribing..."
                : unsubscribeMutation.isPending
                  ? "Unsubscribing..."
                  : isSubscribed
                    ? "Unsubscribe"
                    : "Enable Push"}
            </Button>
          </div>

          {isSubscribed && (
            <Button
              variant="secondary"
              size="sm"
              onClick={() => testMutation.mutate()}
              disabled={testMutation.isPending}
            >
              {testMutation.isPending ? "Sending..." : "Send Test Notification"}
            </Button>
          )}

          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
        </div>
      )}
    </div>
  );
}
