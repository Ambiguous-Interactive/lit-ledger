import fs from "node:fs";
import path from "node:path";

const reportPath = path.resolve(process.cwd(), process.env.ESLINT_STACK_REPORT_PATH ?? "eslint-stack-report.json");
const packageJsonPath = path.resolve(process.cwd(), "package.json");

const requiredPackages = ["eslint", "@eslint/js"];

const packageJson = JSON.parse(fs.readFileSync(packageJsonPath, "utf8"));

function declaredRange(name) {
    return packageJson.devDependencies?.[name] ?? packageJson.dependencies?.[name] ?? null;
}

function declaredMajor(range) {
    if (!range) {
        return null;
    }
    const match = String(range).match(/\d+/);
    return match ? Number(match[0]) : null;
}

function configuredRequiredMajor() {
    const raw = process.env.ESLINT_REQUIRED_MAJOR;
    if (raw === undefined || raw === "") {
        return null;
    }
    const major = Number(raw);
    if (!Number.isInteger(major) || major <= 0) {
        throw new Error(`ESLINT_REQUIRED_MAJOR must be a positive integer, got ${JSON.stringify(raw)}`);
    }
    return major;
}

const explicitRequiredMajor = configuredRequiredMajor();
const eslintMajor = declaredMajor(declaredRange("eslint"));
const cannotInferRequiredMajor = explicitRequiredMajor === null && eslintMajor === null;
const requiredMajor = explicitRequiredMajor ?? eslintMajor;
const policy = explicitRequiredMajor === null ? "match-eslint" : "explicit";

const mismatches = [];
for (const dep of requiredPackages) {
    const range = declaredRange(dep);
    const major = declaredMajor(range);
    if (major === null || major !== requiredMajor) {
        mismatches.push({ dep, range, major, requiredMajor });
    }
}

const report = {
    requiredMajor,
    requiredPackages,
    policy,
    mismatches,
    success: mismatches.length === 0,
};

fs.mkdirSync(path.dirname(reportPath), { recursive: true });
fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`, "utf8");
console.log(
    `eslint guard diagnostics: policy=${policy} required_major=${requiredMajor ?? "unknown"} mismatches=${mismatches.length} report=${reportPath}`,
);

if (mismatches.length > 0) {
    if (cannotInferRequiredMajor) {
        console.error("ESLint stack major cannot be inferred because eslint is not declared.");
    }
    console.error("ESLint stack major mismatch detected:");
    for (const mismatch of mismatches) {
        console.error(
            `  - ${mismatch.dep}: declared=${mismatch.range ?? "missing"}, expected major=${mismatch.requiredMajor ?? "the declared eslint major"}`,
        );
    }
    process.exit(1);
}
