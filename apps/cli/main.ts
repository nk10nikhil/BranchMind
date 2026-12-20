#!/usr/bin/env node
import { controls } from "../../fixtures/combobox/controls.ts";
if (process.argv[2] === "controls")
  console.log(JSON.stringify(await controls()));
else {
  console.error("Usage: branchmind controls");
  process.exitCode = 2;
}
