import { router, useLocalSearchParams } from "expo-router";
import * as React from "react";
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  View,
} from "react-native";

import { useMobileAuth } from "../../src/auth/AuthProvider";
import {
  oidcCallbackExchangeParams,
  prepareOidcCallbackExchange,
} from "../../src/auth/oidcCallbackExchange";

export default function OidcCallback(): React.JSX.Element {
  const params = useLocalSearchParams();
  const { completeOidcSignIn } = useMobileAuth();
  const exchangeStartedRef = React.useRef(false);
  const mountedRef = React.useRef(true);
  const [error, setError] = React.useState<string | null>(null);
  const callbackParams = oidcCallbackExchangeParams(params);

  React.useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  React.useEffect(() => {
    const exchange = prepareOidcCallbackExchange(
      callbackParams,
      exchangeStartedRef,
    );
    if (exchange.kind === "already-started") {
      return;
    }
    if (exchange.kind === "missing") {
      setError("This sign-in link is missing required information.");
      return;
    }

    setError(null);
    void (async () => {
      try {
        await completeOidcSignIn(exchange.code, exchange.state);
        router.replace("/");
      } catch (caught) {
        if (!mountedRef.current) {
          return;
        }
        setError(errorMessage(caught));
      }
    })();
  }, [callbackParams.code, callbackParams.state, completeOidcSignIn]);

  if (error) {
    return (
      <View style={styles.container}>
        <Text style={styles.title}>Sign-in failed</Text>
        <Text accessibilityRole="alert" style={styles.message}>
          {error}
        </Text>
        <Pressable
          accessibilityRole="button"
          onPress={() => router.replace("/")}
          style={({ pressed }) => [
            styles.button,
            pressed ? styles.pressedButton : null,
          ]}
        >
          <Text style={styles.buttonText}>Back to sign in</Text>
        </Pressable>
      </View>
    );
  }

  return (
    <View style={styles.container}>
      <ActivityIndicator size="large" color="#2563eb" />
      <Text style={styles.title}>Signing you in</Text>
      <Text style={styles.message}>Completing secure OIDC handoff.</Text>
    </View>
  );
}

function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "We couldn't complete sign-in. Please try again.";
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    gap: 16,
    padding: 24,
    backgroundColor: "#f8fafc",
  },
  title: {
    color: "#111827",
    fontSize: 24,
    fontWeight: "700",
    textAlign: "center",
  },
  message: {
    color: "#475569",
    fontSize: 16,
    lineHeight: 22,
    textAlign: "center",
  },
  button: {
    alignItems: "center",
    justifyContent: "center",
    minHeight: 52,
    borderRadius: 8,
    paddingHorizontal: 20,
    backgroundColor: "#2563eb",
  },
  buttonText: {
    color: "#ffffff",
    fontSize: 16,
    fontWeight: "700",
  },
  pressedButton: {
    opacity: 0.82,
  },
});
