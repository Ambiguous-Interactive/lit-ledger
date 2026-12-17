import { Navigate, useParams } from "react-router-dom";

// Phase 3: Calibre book history is now an in-page dialog opened from
// BookDetail. The old route `/calibre/books/:bookId/history` survives as a
// redirect so existing bookmarks resolve to the book detail page with the
// history dialog auto-opened via `?history=open`.
export default function CalibreBookHistory() {
  const { bookId } = useParams<{ bookId: string }>();
  if (!bookId) {
    return <Navigate to="/library" replace />;
  }
  return <Navigate to={`/books/${bookId}?history=open`} replace />;
}
