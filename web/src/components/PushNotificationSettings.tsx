import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getVAPIDPublicKey,
  subscribePush,
  unsubscribePush,
  testPush,
  getPushSubscriptions,
} from "../lib/api";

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
    <div className="rounded-lg border border-gray-200 bg-white p-4 dark:border-gray-700 dark:bg-gray-800">
      <h3 className="mb-3 text-lg font-semibold text-gray-900 dark:text-gray-100">
        Push Notifications
      </h3>

      {!pushSupported && (
        <p className="text-sm text-gray-500 dark:text-gray-400">
          Push notifications are not supported in this browser.
        </p>
      )}

      {pushSupported && (
        <div className="space-y-3">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-sm font-medium text-gray-700 dark:text-gray-300">
                Browser Push Notifications
              </p>
              <p className="text-xs text-gray-500 dark:text-gray-400">
                {isSubscribed
                  ? `Subscribed (${subscriptions?.data.length ?? 0} device${(subscriptions?.data.length ?? 0) !== 1 ? "s" : ""})`
                  : "Not subscribed"}
              </p>
            </div>
            <button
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
              className={`rounded-md px-3 py-1.5 text-sm font-medium transition-colors ${
                isSubscribed
                  ? "bg-red-100 text-red-700 hover:bg-red-200 dark:bg-red-900/30 dark:text-red-400"
                  : "bg-blue-100 text-blue-700 hover:bg-blue-200 dark:bg-blue-900/30 dark:text-blue-400"
              } disabled:opacity-50`}
            >
              {subscribeMutation.isPending || isSubscribing
                ? "Subscribing..."
                : unsubscribeMutation.isPending
                  ? "Unsubscribing..."
                  : isSubscribed
                    ? "Unsubscribe"
                    : "Enable Push"}
            </button>
          </div>

          {isSubscribed && (
            <button
              onClick={() => testMutation.mutate()}
              disabled={testMutation.isPending}
              className="rounded-md bg-gray-100 px-3 py-1.5 text-sm font-medium text-gray-700 transition-colors hover:bg-gray-200 disabled:opacity-50 dark:bg-gray-700 dark:text-gray-300 dark:hover:bg-gray-600"
            >
              {testMutation.isPending ? "Sending..." : "Send Test Notification"}
            </button>
          )}

          {error && (
            <p className="text-sm text-red-600 dark:text-red-400">{error}</p>
          )}
        </div>
      )}
    </div>
  );
}
