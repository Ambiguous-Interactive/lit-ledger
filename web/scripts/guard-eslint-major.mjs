import fs from "node:fs";
import path from "node:path";

const reportPath = path.resolve(process.cwd(), process.env.ESLINT_STACK_REPORT_PATH ?? "eslint-stack-report.json");
const packageJsonPath = path.resolve(process.cwd(), "package.json");

const requiredMajor = Number(process.env.ESLINT_REQUIRED_MAJOR ?? "9");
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

const mismatches = [];
for (const dep of requiredPackages) {
    const range = declaredRange(dep);
    const major = declaredMajor(range);
    if (major !== requiredMajor) {
        mismatches.push({ dep, range, major, requiredMajor });
    }
}

const report = {
    requiredMajor,
    requiredPackages,
    mismatches,
    success: mismatches.length === 0,
};

fs.mkdirSync(path.dirname(reportPath), { recursive: true });
fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`, "utf8");
console.log(`eslint guard diagnostics: required_major=${requiredMajor} mismatches=${mismatches.length} report=${reportPath}`);

if (mismatches.length > 0) {
    console.error("ESLint stack major mismatch detected:");
    for (const mismatch of mismatches) {
        console.error(`  - ${mismatch.dep}: declared=${mismatch.range ?? "missing"}, expected major=${mismatch.requiredMajor}`);
    }
    process.exit(1);
}
