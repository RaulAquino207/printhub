// Import rules of the web app (docs/adr/0004-architecture-import-checks.md).
/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: "no-circle-between-files",
      comment: "Two files that need each other are one file, or miss a third.",
      severity: "error",
      from: {},
      to: { circular: true },
    },
    {
      name: "no-circle-between-folders",
      comment: "Two subjects that need each other are one subject.",
      severity: "error",
      scope: "folder",
      from: {},
      to: { circular: true },
    },
    {
      name: "generic-code-does-not-know-subjects",
      comment: "components/, hooks/ and lib/ serve every subject.",
      severity: "error",
      from: { path: "^(components|hooks|lib)/" },
      to: { path: "^(app|features)/" },
    },
    {
      name: "subjects-do-not-know-routes",
      comment: "app/ uses features/, never the other way around.",
      severity: "error",
      from: { path: "^features/" },
      to: { path: "^app/" },
    },
    {
      name: "subjects-stand-alone",
      comment: "A subject imports no other subject. Exception below.",
      severity: "error",
      from: { path: "^features/([^/]+)/", pathNot: "^features/jobs/" },
      to: { path: "^features/", pathNot: "^features/$1/" },
    },
    {
      name: "jobs-use-only-printers",
      comment: "A print job needs a printer, and nothing else.",
      severity: "error",
      from: { path: "^features/jobs/" },
      to: { path: "^features/", pathNot: "^features/(jobs|printers)/" },
    },
  ],
  options: {
    doNotFollow: { path: "node_modules" },
    tsConfig: { fileName: "tsconfig.json" },
    tsPreCompilationDeps: true,
  },
}
