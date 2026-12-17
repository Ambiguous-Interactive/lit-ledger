const id = process.env["INPUT_ARTIFACT-ID"] ?? "";
// The downloader parses artifact IDs as JavaScript numbers.
if (!/^[1-9][0-9]*$/.test(id) || !Number.isSafeInteger(Number(id))) {
  console.error(
    "::error::Expected one positive artifact ID from the upload step",
  );
  process.exitCode = 1;
}
