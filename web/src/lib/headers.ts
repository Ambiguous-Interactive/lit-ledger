interface HeaderForEachLike {
  forEach(callback: (value: string, key: string) => void): void;
}

export function headersToPlainObject(
  headers: HeadersInit | undefined,
): Record<string, string> {
  const result: Record<string, string> = {};
  if (!headers) {
    return result;
  }
  if (hasHeaderForEach(headers)) {
    headers.forEach((value, key) => {
      result[key] = value;
    });
    return result;
  }
  if (Array.isArray(headers)) {
    for (const [key, value] of headers) {
      result[key] = value;
    }
    return result;
  }
  const objectHeaders = { ...(headers as Record<string, string>) };
  if (Object.keys(objectHeaders).length > 0) {
    return objectHeaders;
  }
  if (typeof Headers !== "undefined") {
    try {
      const normalizedHeaders = new Headers(headers);
      normalizedHeaders.forEach((value, key) => {
        result[key] = value;
      });
      return result;
    } catch {
      // Fall through to structural handling for non-standard HeadersInit shapes.
    }
  }
  return objectHeaders;
}

export function hasHeader(
  headers: Record<string, string>,
  name: string,
): boolean {
  const normalizedName = name.toLowerCase();
  return Object.keys(headers).some(
    (key) => key.toLowerCase() === normalizedName,
  );
}

export function setHeader(
  headers: Record<string, string>,
  name: string,
  value: string,
): void {
  deleteHeader(headers, name);
  headers[name] = value;
}

export function deleteHeader(
  headers: Record<string, string>,
  name: string,
): void {
  const normalizedName = name.toLowerCase();
  for (const existingName of Object.keys(headers)) {
    if (existingName.toLowerCase() === normalizedName) {
      delete headers[existingName];
    }
  }
}

function hasHeaderForEach(headers: unknown): headers is HeaderForEachLike {
  return (
    !Array.isArray(headers) &&
    typeof (headers as { forEach?: unknown }).forEach === "function"
  );
}
