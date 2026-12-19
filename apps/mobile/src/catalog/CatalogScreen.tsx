import { ApiError } from "@lit-ledger/api-client";
import { useRouter } from "expo-router";
import { useQueryClient } from "@tanstack/react-query";
import * as React from "react";
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from "react-native";

import { useMobileAuth } from "../auth/AuthProvider";
import { useSessionApi } from "../data/MobileQueryProvider";
import { useCurrentPrincipal } from "../data/principal";
import { useTheme } from "../theme/ThemeProvider";
import type { Theme } from "../theme/tokens";
import { useBooks, useBookSearch, useLibraries } from "./catalogApi";

/**
 * The signed-in home screen: the library switcher, the paginated book list
 * and catalog search (M2). The server scopes every page to the principal's
 * active memberships, so a library the user no longer belongs to answers
 * 403, and the screen falls back to every visible library.
 */
export default function CatalogScreen(): React.JSX.Element {
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const router = useRouter();
  const { logout } = useMobileAuth();
  const { data: principal } = useCurrentPrincipal();

  const [selectedLibraryId, setSelectedLibraryId] = React.useState<
    number | null
  >(null);
  const [searchText, setSearchText] = React.useState("");
  const [submittedSearch, setSubmittedSearch] = React.useState("");
  const [actionError, setActionError] = React.useState<string | null>(null);

  const libraries = useLibraries();
  const books = useBooks({ libraryId: selectedLibraryId });
  const search = useBookSearch({
    q: submittedSearch,
    libraryId: selectedLibraryId,
  });
  const searching = submittedSearch.trim().length > 0;
  const catalog = searching ? search : books;

  // A revoked membership answers 403 on a scoped request. Fall back to
  // every visible library and refresh the whole catalog cache, so the
  // switcher and the list no longer show the lost library's data.
  const [accessNotice, setAccessNotice] = React.useState(false);
  const scopedForbidden =
    catalog.isError &&
    catalog.error instanceof ApiError &&
    catalog.error.status === 403 &&
    selectedLibraryId !== null;
  const queryClient = useQueryClient();
  const sessionApi = useSessionApi();
  React.useEffect(() => {
    if (!scopedForbidden) {
      return;
    }
    setSelectedLibraryId(null);
    setAccessNotice(true);
    void queryClient.refetchQueries({
      queryKey: [...sessionApi.scope, "catalog"],
    });
  }, [queryClient, scopedForbidden, sessionApi.scope]);

  const onSignOut = async () => {
    setActionError(null);
    try {
      await logout();
    } catch {
      setActionError("Signing out failed. Please try again.");
    }
  };

  const onSubmitSearch = () => {
    setSubmittedSearch(searchText);
  };

  const onClearSearch = () => {
    setSearchText("");
    setSubmittedSearch("");
  };

  const openBook = (bookId: number) => {
    router.push({
      pathname: "/book/[id]",
      params: { id: String(bookId) },
    });
  };

  const bookRows = catalog.data
    ? catalog.data.pages.flatMap((page) => page.data)
    : [];
  const libraryChoices = libraries.data ?? [];

  return (
    <ScrollView
      contentContainerStyle={styles.container}
      keyboardShouldPersistTaps="handled"
    >
      <View style={styles.header}>
        <Text style={styles.eyebrow}>lit-ledger</Text>
        <Text style={styles.title}>Your catalog</Text>
        {principal ? (
          <>
            <Text style={styles.subtitle}>
              Signed in as {principal.user.displayName}
            </Text>
            {principal.user.email ? (
              <Text style={styles.metaText}>{principal.user.email}</Text>
            ) : null}
            <View style={styles.accountRow}>
              <Pressable
                accessibilityRole="button"
                onPress={() => {
                  router.push("/settings");
                }}
                style={({ pressed }) => [
                  styles.settingsButton,
                  pressed ? styles.pressedButton : null,
                ]}
                testID="catalog-settings"
              >
                <Text style={styles.settingsButtonText}>Settings</Text>
              </Pressable>
              <Pressable
                accessibilityRole="button"
                onPress={onSignOut}
                style={({ pressed }) => [
                  styles.signOutButton,
                  pressed ? styles.pressedButton : null,
                ]}
                testID="catalog-sign-out"
              >
                <Text style={styles.signOutButtonText}>Sign out</Text>
              </Pressable>
            </View>
          </>
        ) : null}
      </View>

      <View style={styles.switcher}>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel="All libraries"
          accessibilityState={{ selected: selectedLibraryId === null }}
          onPress={() => {
            setSelectedLibraryId(null);
            setAccessNotice(false);
          }}
          style={[
            styles.chip,
            selectedLibraryId === null ? styles.chipActive : null,
          ]}
          testID="library-chip-all"
        >
          <Text
            style={[
              styles.chipText,
              selectedLibraryId === null ? styles.chipTextActive : null,
            ]}
          >
            All libraries
          </Text>
        </Pressable>
        {libraryChoices.map((library) => (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={library.name}
            accessibilityState={{
              selected: selectedLibraryId === library.id,
            }}
            key={library.id}
            onPress={() => {
              setSelectedLibraryId(library.id);
              setAccessNotice(false);
            }}
            style={[
              styles.chip,
              selectedLibraryId === library.id ? styles.chipActive : null,
            ]}
            testID={`library-chip-${String(library.id)}`}
          >
            <Text
              style={[
                styles.chipText,
                selectedLibraryId === library.id ? styles.chipTextActive : null,
              ]}
            >
              {library.name}
            </Text>
          </Pressable>
        ))}
      </View>

      {accessNotice ? (
        <Text accessibilityRole="alert" style={styles.accessNoticeText}>
          You no longer have access to that library. Showing every library you
          can see.
        </Text>
      ) : null}

      <View style={styles.searchRow}>
        <TextInput
          onChangeText={setSearchText}
          onSubmitEditing={onSubmitSearch}
          placeholder="Search titles"
          placeholderTextColor={theme.colors.fg3}
          style={styles.searchInput}
          testID="catalog-search"
          value={searchText}
        />
        <Pressable
          accessibilityRole="button"
          onPress={onSubmitSearch}
          style={styles.searchButton}
          testID="catalog-search-submit"
        >
          <Text style={styles.searchButtonText}>Search</Text>
        </Pressable>
        {searching ? (
          <Pressable
            accessibilityRole="button"
            onPress={onClearSearch}
            style={styles.clearButton}
            testID="catalog-search-clear"
          >
            <Text style={styles.clearButtonText}>Clear</Text>
          </Pressable>
        ) : null}
      </View>

      {actionError ? (
        <Text accessibilityRole="alert" style={styles.errorText}>
          {actionError}
        </Text>
      ) : null}

      {libraries.isPending ? (
        <View style={styles.stateRow}>
          <ActivityIndicator size="small" color={theme.colors.accent} />
          <Text style={styles.stateText}>Loading libraries</Text>
        </View>
      ) : null}

      {libraries.isError ? (
        <View style={styles.stateRow}>
          <Text accessibilityRole="alert" style={styles.errorText}>
            Couldn&apos;t load your libraries.
          </Text>
          <Pressable
            accessibilityRole="button"
            onPress={() => void libraries.refetch()}
            style={styles.retryInlineButton}
            testID="libraries-retry"
          >
            <Text style={styles.retryButtonText}>Retry</Text>
          </Pressable>
        </View>
      ) : null}

      {catalog.isPending ? (
        <View style={styles.stateRow}>
          <ActivityIndicator size="small" color={theme.colors.accent} />
          <Text style={styles.stateText}>
            {searching ? "Searching books" : "Loading books"}
          </Text>
        </View>
      ) : null}

      {catalog.isError && !scopedForbidden ? (
        <View style={styles.statePanel}>
          {scopedForbidden ? (
            <Text accessibilityRole="alert" style={styles.stateText}>
              You no longer have access to that library. Showing every library
              you can see.
            </Text>
          ) : (
            <>
              <Text accessibilityRole="alert" style={styles.errorText}>
                Couldn&apos;t load your books.
              </Text>
              <Pressable
                accessibilityRole="button"
                onPress={() => void catalog.refetch()}
                style={styles.retryButton}
                testID="catalog-retry"
              >
                <Text style={styles.retryButtonText}>Retry</Text>
              </Pressable>
            </>
          )}
        </View>
      ) : null}

      {catalog.isSuccess && bookRows.length === 0 ? (
        <View style={styles.statePanel}>
          <Text style={styles.stateText}>
            {searching
              ? "No books match your search."
              : "No books yet. Books added to your libraries appear here."}
          </Text>
        </View>
      ) : null}

      {bookRows.length > 0 ? (
        <View>
          {bookRows.map((book) => (
            <Pressable
              key={book.id}
              accessibilityRole="button"
              accessibilityLabel={`Open ${book.title}`}
              onPress={() => openBook(book.id)}
              style={({ pressed }) => [
                styles.bookRow,
                pressed ? styles.pressedButton : null,
              ]}
              testID={`book-${String(book.id)}`}
            >
              <View style={styles.bookCover}>
                <Text style={styles.bookCoverText}>
                  {book.title.slice(0, 1).toUpperCase()}
                </Text>
              </View>
              <View style={styles.bookText}>
                <Text style={styles.bookTitle}>{book.title}</Text>
                {book.subtitle ? (
                  <Text style={styles.bookSubtitle}>{book.subtitle}</Text>
                ) : null}
                <Text style={styles.bookMeta}>
                  {book.mediaType === "unknown"
                    ? "book"
                    : `${book.mediaType} book`}
                  {selectedLibraryId === null ? " · every library" : ""}
                </Text>
              </View>
            </Pressable>
          ))}
          {catalog.hasNextPage ? (
            <Pressable
              accessibilityRole="button"
              onPress={() => void catalog.fetchNextPage()}
              style={({ pressed }) => [
                styles.loadMoreButton,
                pressed ? styles.pressedButton : null,
              ]}
              testID="catalog-load-more"
            >
              <Text style={styles.loadMoreText}>Load more books</Text>
            </Pressable>
          ) : null}
          {catalog.isFetchingNextPage ? (
            <View style={styles.stateRow}>
              <ActivityIndicator size="small" color={theme.colors.accent} />
              <Text style={styles.stateText}>Loading more books</Text>
            </View>
          ) : null}
        </View>
      ) : null}
    </ScrollView>
  );
}

function createStyles(theme: Theme) {
  const { colors, radii, spacing, typography } = theme;
  return StyleSheet.create({
    container: {
      flexGrow: 1,
      paddingHorizontal: 24,
      paddingVertical: 48,
      backgroundColor: colors.bgCanvas,
      gap: 16,
    },
    header: {
      gap: 8,
    },
    eyebrow: {
      ...typography.eyebrow,
      color: colors.accent,
    },
    title: {
      ...typography.title,
      color: colors.fg1,
    },
    subtitle: {
      ...typography.body,
      color: colors.fg3,
    },
    metaText: {
      ...typography.mono,
      color: colors.fg3,
    },
    accountRow: {
      flexDirection: "row",
      flexWrap: "wrap",
      gap: 8,
    },
    settingsButton: {
      alignSelf: "flex-start",
      alignItems: "center",
      justifyContent: "center",
      minHeight: 40,
      paddingHorizontal: 14,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.bgElev,
      marginTop: 4,
    },
    settingsButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    signOutButton: {
      alignSelf: "flex-start",
      alignItems: "center",
      justifyContent: "center",
      minHeight: 40,
      paddingHorizontal: 14,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
      marginTop: 4,
    },
    signOutButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    switcher: {
      flexDirection: "row",
      flexWrap: "wrap",
      gap: 8,
    },
    chip: {
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.pill,
      paddingHorizontal: 14,
      paddingVertical: 8,
      backgroundColor: colors.bgElev,
    },
    chipActive: {
      borderColor: colors.accent,
      backgroundColor: colors.accent,
    },
    chipText: {
      ...typography.label,
      color: colors.fg1,
    },
    chipTextActive: {
      color: colors.fgOnAccent,
    },
    searchRow: {
      flexDirection: "row",
      alignItems: "center",
      gap: 8,
    },
    searchInput: {
      flex: 1,
      minHeight: 48,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      paddingHorizontal: 14,
      paddingVertical: 10,
      color: colors.fg1,
      backgroundColor: colors.bgElev,
      fontSize: typography.body.fontSize,
      fontFamily: theme.fonts.sans,
    },
    searchButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 48,
      paddingHorizontal: 16,
      borderRadius: radii.md,
      backgroundColor: colors.accent,
    },
    searchButtonText: {
      ...typography.label,
      color: colors.fgOnAccent,
    },
    clearButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 48,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    clearButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    stateRow: {
      flexDirection: "row",
      alignItems: "center",
      gap: 12,
      paddingVertical: 8,
    },
    statePanel: {
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      padding: spacing.cardPadding,
      gap: 12,
      backgroundColor: colors.bgCard,
      ...theme.elevation.sm,
    },
    stateText: {
      ...typography.body,
      color: colors.fg2,
    },
    errorText: {
      ...typography.caption,
      color: colors.error500,
    },
    accessNoticeText: {
      ...typography.caption,
      color: colors.warn500,
    },
    retryButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 44,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    retryInlineButton: {
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    retryButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    bookRow: {
      flexDirection: "row",
      alignItems: "center",
      gap: 12,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      padding: 12,
      marginBottom: 8,
      backgroundColor: colors.bgCard,
      ...theme.elevation.sm,
    },
    bookCover: {
      width: 44,
      height: 60,
      borderRadius: radii.sm,
      alignItems: "center",
      justifyContent: "center",
      backgroundColor: colors.bgSidebar,
    },
    bookCoverText: {
      ...typography.heading,
      color: colors.accent,
    },
    bookText: {
      flex: 1,
      gap: 2,
    },
    bookTitle: {
      ...typography.label,
      fontSize: 15,
      color: colors.fg1,
    },
    bookSubtitle: {
      ...typography.caption,
      color: colors.fg2,
    },
    bookMeta: {
      ...typography.caption,
      color: colors.fg3,
    },
    loadMoreButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 48,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    loadMoreText: {
      ...typography.label,
      color: colors.fg1,
    },
    pressedButton: {
      opacity: 0.82,
    },
  });
}
