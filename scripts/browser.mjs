import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {access, mkdir, writeFile} from "node:fs/promises";
import {once} from "node:events";
import {resolve} from "node:path";
import {chromium} from "playwright-core";

const dir = resolve(process.env.QUILL_BROWSER_EVIDENCE ?? "evidence/browser");
await mkdir(dir, {recursive:true});
const binary = resolve(process.env.QUILL_BIN ?? "bin/quill");
const programs = [];
async function serve(args) {
  const child = spawn(binary, ["serve","-listen","127.0.0.1:0",...args],{stdio:["ignore","ignore","pipe"]});
  programs.push(child);
  return await new Promise((resolveAddress,reject) => {
    let logs = "";
    const timer = setTimeout(() => reject(new Error("Studio startup timed out: " + logs)),12000);
    child.once("error",error => { clearTimeout(timer); reject(error); });
    child.once("exit",code => { clearTimeout(timer); reject(new Error("Studio exited " + code + ": " + logs)); });
    child.stderr.on("data",chunk => {
      logs += chunk.toString();
      const address=logs.match(/http:\/\/127\.0\.0\.1:\d+/)?.[0];
      if(address){clearTimeout(timer);resolveAddress(address);}
    });
  });
}
async function applicationChrome() {
  if (process.env.QUILL_CHROME) return process.env.QUILL_CHROME;
  const path = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  if (process.platform !== "darwin") return undefined;
  try { await access(path); return path; } catch { return undefined; }
}
const checks=[];
const errors=[];
let browser;
try {
  const suffix=Date.now().toString(36);
  const address=await serve(["-account","browser-sandbox-"+suffix,"-mode","sandbox","-demo","-at","2026-03-12T14:00:00Z"]);
  const disabled=await serve(["-account","browser-disabled-"+suffix]);
  browser=await chromium.launch({headless:true,executablePath:await applicationChrome()});
  const page=await browser.newPage({viewport:{width:1440,height:960},timezoneId:"UTC"});
  page.on("pageerror",error => errors.push(error.message));
  await page.goto(address);
  await page.locator("#rail-mode").getByText("Sandbox · simulated sends").waitFor();
  assert.equal(await page.locator("#sent-count").textContent(),"1");
  assert.equal(await page.locator("#held-count").textContent(),"2");
  await page.screenshot({path:resolve(dir,"quill-relay-studio.png")});
  checks.push("demo dashboard shows one receipt and two holds");

  await page.getByRole("link",{name:"Source review",exact:true}).click();
  await page.getByRole("heading",{name:"Weekend seed swap"}).waitFor();
  await page.getByRole("heading",{name:"Market debate"}).waitFor();
  checks.push("research shows source and trend snapshots");

  await page.getByRole("link",{name:"Composer",exact:true}).click();
  const draft=page.locator("#draft");
  await draft.locator("[name=id]").fill("browser-story");
  await draft.locator("[name=body]").fill("A browser-authored sandbox post.");
  await page.locator("#preview").getByText("A browser-authored sandbox post.").waitFor();
  await draft.getByRole("button",{name:"Save version"}).click();
  await page.getByRole("status").getByText("Draft version saved.").waitFor();
  const history=page.locator("#draft-history").locator(".row").filter({hasText:"browser-story"});
  await history.getByRole("button",{name:"Use version"}).click();
  await page.locator("#approve").getByRole("button",{name:"Approve",exact:true}).click();
  await page.getByRole("status").getByText("Draft version approved.").waitFor();
  await page.locator("#schedule [name=due]").fill("2026-03-12T13:59");
  await page.locator("#schedule").getByRole("button",{name:"Queue action"}).click();
  await page.getByRole("status").getByText("Action queued.").waitFor();
  await page.getByRole("link",{name:"Calendar",exact:true}).click();
  await page.getByRole("button",{name:"Run due work"}).click();
  await page.getByRole("status").getByText("Due work processed.").waitFor();
  await page.getByRole("link",{name:"Delivery ledger",exact:true}).click();
  await page.locator("#all-queue").getByText("browser-story-v1",{exact:true}).waitFor();
  assert.match(await page.locator("#all-queue .row").filter({hasText:"browser-story-v1"}).innerText(),/confirmed/);
  await page.locator("#receipts .row").nth(1).waitFor();
  assert.equal(await page.locator("#receipts .row").count(),2);
  checks.push("normal studio entry points save, approve, schedule and confirm a sandbox post");

  await page.getByRole("button",{name:"Pause publisher"}).click();
  await page.getByRole("status").getByText("Publisher paused.").waitFor();
  assert.match(await page.locator("#ledger-mode").innerText(),/publisher paused/);
  await page.getByRole("button",{name:"Resume publisher"}).click();
  await page.getByRole("status").getByText("Publisher resumed.").waitFor();
  checks.push("publisher pause and resume are visible in the ledger");

  const request = await page.request.post(address + "/api/pause",{data:{paused:true},headers:{Origin:"https://external.example"}});
  assert.equal(request.status(),403);
  checks.push("cross-origin mutation is rejected");

  const mobile=await browser.newPage({viewport:{width:390,height:844},timezoneId:"UTC",isMobile:true,deviceScaleFactor:1});
  mobile.on("pageerror",error => errors.push(error.message));
  await mobile.goto(disabled);
  await mobile.locator("#rail-mode").getByText("X provider disabled").waitFor();
  assert.equal(await mobile.locator("#sent-count").textContent(),"0");
  assert.equal(await mobile.evaluate(() => document.documentElement.scrollWidth <= innerWidth),true);
  await mobile.screenshot({path:resolve(dir,"quill-relay-disabled.png")});
  checks.push("disabled provider is visible at a 390px viewport");
  assert.deepEqual(errors,[]);
  await writeFile(resolve(dir,"browser.json"), JSON.stringify({browser:browser.version(),checks},null,2)+"\n");
  console.log(JSON.stringify({checks}));
} finally {
  if(browser) await browser.close();
  await Promise.all(programs.map(async child => {
    if(child.exitCode !== null) return;
    const stopped=once(child,"exit");
    child.kill("SIGTERM");
    await stopped;
  }));
}
