#!/usr/bin/env node
// Extract SERVICES array from mission.js and emit JSON to stdout.
// Usage: node mission_to_json.js <path/to/mission.js>
'use strict';
const fs = require('fs');
const src = fs.readFileSync(process.argv[2], 'utf8');
const m = src.match(/const SERVICES\s*=\s*(\[[\s\S]*?\n\s*\]);/);
if (!m) { process.stderr.write('no SERVICES array found\n'); process.exit(1); }
const SERVICES = eval('(' + m[1] + ')');
process.stdout.write(JSON.stringify(SERVICES));
