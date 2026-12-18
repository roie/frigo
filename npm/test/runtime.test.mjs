import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { pathToFileURL } from "node:url";

assert.ok(
	process.env.FRIGO_TEST_PACKAGE_ROOT,
	"FRIGO_TEST_PACKAGE_ROOT must name the installed package",
);
const runtime = await import(
	pathToFileURL(path.join(process.env.FRIGO_TEST_PACKAGE_ROOT, "bin/install.js"))
);

const validEntry = {
	asset: "frigo-linux-x64.gz",
	sha256: "a".repeat(64),
	compressedSize: 10,
	binarySha256: "b".repeat(64),
	binarySize: 20,
};

test("targetFor maps all six supported targets", () => {
	assert.deepEqual(runtime.targetFor("linux", "x64"), {
		triple: "linux-x64",
		extension: "",
	});
	assert.deepEqual(runtime.targetFor("linux", "arm64"), {
		triple: "linux-arm64",
		extension: "",
	});
	assert.deepEqual(runtime.targetFor("darwin", "x64"), {
		triple: "darwin-x64",
		extension: "",
	});
	assert.deepEqual(runtime.targetFor("darwin", "arm64"), {
		triple: "darwin-arm64",
		extension: "",
	});
	assert.deepEqual(runtime.targetFor("win32", "x64"), {
		triple: "win32-x64",
		extension: ".exe",
	});
	assert.deepEqual(runtime.targetFor("win32", "arm64"), {
		triple: "win32-arm64",
		extension: ".exe",
	});
	assert.throws(
		() => runtime.targetFor("sunos", "riscv64"),
		/Unsupported platform.*sunos-riscv64/,
	);
});

test("defaultCacheRoot follows host conventions", () => {
	assert.equal(
		runtime.defaultCacheRoot("linux", { XDG_CACHE_HOME: "/xdg" }, "/home/me"),
		"/xdg/frigo",
	);
	assert.equal(
		runtime.defaultCacheRoot("linux", {}, "/home/me"),
		"/home/me/.cache/frigo",
	);
	assert.equal(
		runtime.defaultCacheRoot("darwin", {}, "/Users/me"),
		"/Users/me/Library/Caches/frigo",
	);
	assert.equal(
		runtime.defaultCacheRoot(
			"win32",
			{ LOCALAPPDATA: "C:\\Local" },
			"C:\\Users\\me",
		),
		"C:\\Local\\frigo\\Cache",
	);
	assert.equal(
		runtime.defaultCacheRoot("win32", {}, "C:\\Users\\me"),
		"C:\\Users\\me\\AppData\\Local\\frigo\\Cache",
	);
});

test("FRIGO_CACHE_DIR overrides the default cache", () => {
	assert.equal(
		runtime.defaultCacheRoot(
			process.platform,
			{ FRIGO_CACHE_DIR: "./relative-cache" },
			os.homedir(),
		),
		path.resolve("relative-cache"),
	);
});

test("validateEntry accepts all five integrity fields", () => {
	assert.doesNotThrow(() => runtime.validateEntry(validEntry, "linux-x64"));
});

test("validateEntry requires binarySha256", () => {
	const entry = { ...validEntry };
	delete entry.binarySha256;
	assert.throws(() => runtime.validateEntry(entry, "linux-x64"), /binarySha256/);
});

test("validateEntry rejects unsafe asset names and malformed integrity", () => {
	assert.throws(
		() =>
			runtime.validateEntry(
				{ ...validEntry, asset: "../frigo-linux-x64.gz" },
				"linux-x64",
			),
		/asset/,
	);
	assert.throws(
		() =>
			runtime.validateEntry({ ...validEntry, sha256: "not-a-hash" }, "linux-x64"),
		/sha256/,
	);
	assert.throws(
		() => runtime.validateEntry({ ...validEntry, binarySize: 0 }, "linux-x64"),
		/binarySize/,
	);
});

test("lock release does not remove a replacement lock", async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-lock-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const lockPath = path.join(root, "binary.lock");
	const release = await runtime.acquireLock(lockPath);
	fs.writeFileSync(lockPath, "replacement-owner\n");
	release();
	assert.equal(fs.readFileSync(lockPath, "utf8"), "replacement-owner\n");
});

test("lock is released when the holder is interrupted", { skip: process.platform === "win32" }, async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-signal-lock-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const lockPath = path.join(root, "binary.lock");
	const installUrl = pathToFileURL(
		path.join(process.env.FRIGO_TEST_PACKAGE_ROOT, "bin/install.js"),
	).href;
	const child = spawn(
		process.execPath,
		[
			"--input-type=module",
			"-e",
			`const { acquireLock } = await import(${JSON.stringify(installUrl)});
			await acquireLock(${JSON.stringify(lockPath)});
			process.stdout.write("locked\\n");
			setInterval(() => {}, 1000);`,
		],
		{ stdio: ["ignore", "pipe", "inherit"] },
	);
	t.after(() => child.kill("SIGKILL"));
	await new Promise((resolve) => child.stdout.once("data", resolve));
	const exited = new Promise((resolve) => child.once("exit", (_code, signal) => resolve(signal)));
	child.kill("SIGINT");
	assert.equal(await exited, "SIGINT");
	assert.equal(fs.existsSync(lockPath), false);
});

test("interrupting lock creation does not strand the lock", { skip: process.platform === "win32", timeout: 5000 }, async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-signal-open-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const lockPath = path.join(root, "binary.lock");
	const installUrl = pathToFileURL(
		path.join(process.env.FRIGO_TEST_PACKAGE_ROOT, "bin/install.js"),
	).href;
	const child = spawn(process.execPath, ["--input-type=module", "-e", `
		import fs from "node:fs";
		const lockPath = ${JSON.stringify(lockPath)};
		const { acquireLock } = await import(${JSON.stringify(installUrl)});
		const openSync = fs.openSync;
		let interrupted = false;
		fs.openSync = (...args) => {
			const fd = openSync(...args);
			if (args[0] === lockPath && args[1] === "wx") {
				interrupted = true;
				process.kill(process.pid, "SIGTERM");
			}
			return fd;
		};
		await acquireLock(lockPath);
		if (!interrupted) throw new Error("lock creation was not interrupted");
		setInterval(() => {}, 1000);
	`], { stdio: "inherit" });
	t.after(() => child.kill("SIGKILL"));
	const signal = await new Promise((resolve) => child.once("exit", (_code, signal) => resolve(signal)));
	assert.equal(signal, "SIGTERM");
	assert.equal(fs.existsSync(lockPath), false);
});

async function listen(t, server) {
	await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
	t.after(() => new Promise((resolve) => server.close(resolve)));
	return server.address().port;
}

test("requestWithRedirects follows redirects and enforces size", async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-download-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const body = Buffer.from("downloaded-binary");
	const server = http.createServer((request, response) => {
		if (request.url === "/redirect") {
			response.writeHead(302, { location: "/asset" }).end();
			return;
		}
		response.writeHead(200, { "content-length": body.length }).end(body);
	});
	const port = await listen(t, server);
	const destination = path.join(root, "asset.gz");
	await runtime.requestWithRedirects(
		`http://127.0.0.1:${port}/redirect`,
		destination,
		body.length,
	);
	assert.deepEqual(fs.readFileSync(destination), body);
});

test("requestWithRedirects shares one timeout across redirects", async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-timeout-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const body = Buffer.from("ok");
	const server = http.createServer((request, response) => {
		if (request.url === "/redirect") {
			setTimeout(() => response.writeHead(302, { location: "/slow" }).end(), 40);
			return;
		}
		setTimeout(
			() => response.writeHead(200, { "content-length": body.length }).end(body),
			40,
		);
	});
	const port = await listen(t, server);
	await assert.rejects(
		runtime.requestWithRedirects(
			`http://127.0.0.1:${port}/redirect`,
			path.join(root, "asset.gz"),
			body.length,
			10,
			60,
		),
		/timed out after 60ms/,
	);
});

test("download retries share one deadline", async (t) => {
	const root = fs.mkdtempSync(
		path.join(os.tmpdir(), "frigo-retry-deadline-test-"),
	);
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const server = http.createServer((_request, response) => {
		response.writeHead(500).end("retry");
	});
	const port = await listen(t, server);
	await assert.rejects(
		runtime.downloadWithRetries(
			`http://127.0.0.1:${port}/asset`,
			path.join(root, "asset.gz"),
			2,
			{
				attemptTimeoutMs: 100,
				totalTimeoutMs: 60,
				maxRetries: 3,
				retryDelayMs: 40,
			},
		),
		/timed out after 60ms/,
	);
});

test("old cache lock is preserved on timeout", async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-old-lock-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const lockPath = path.join(root, "binary.lock");
	const owner = "old-owner\n";
	fs.writeFileSync(lockPath, owner);
	const oldTime = new Date(Date.now() - 10 * 60 * 1000);
	fs.utimesSync(lockPath, oldTime, oldTime);

	await assert.rejects(
		runtime.acquireLock(lockPath, { maxWaitMs: 25, pollMs: 5 }),
		(error) => {
			assert.match(error.message, /verify that no Frigo installer is running/);
			assert.match(error.message, /remove it manually/);
			assert.match(
				error.message,
				new RegExp(lockPath.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")),
			);
			return true;
		},
	);
	assert.equal(fs.readFileSync(lockPath, "utf8"), owner);
});

test("requestWithRedirects honors HTTP_PROXY", async (t) => {
	const root = fs.mkdtempSync(path.join(os.tmpdir(), "frigo-proxy-test-"));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	const body = Buffer.from("proxied-binary");
	const target = http.createServer((_request, response) => {
		response.writeHead(200, { "content-length": body.length }).end(body);
	});
	const targetPort = await listen(t, target);
	let proxyRequests = 0;
	const proxy = http.createServer((request, response) => {
		proxyRequests += 1;
		const upstream = http.request(request.url, { agent: false }, (incoming) => {
			response.writeHead(incoming.statusCode, incoming.headers);
			incoming.pipe(response);
		});
		upstream.on("error", () => response.destroy());
		response.on("close", () => upstream.destroy());
		request.pipe(upstream);
	});
	proxy.on("connect", (request, client, head) => {
		proxyRequests += 1;
		const [host, port] = request.url.split(":");
		const upstream = net.connect(Number(port), host, () => {
			client.write("HTTP/1.1 200 Connection Established\r\n\r\n");
			if (head.length > 0) upstream.write(head);
			upstream.pipe(client);
			client.pipe(upstream);
		});
	});
	const proxyPort = await listen(t, proxy);
	const previous = {
		HTTP_PROXY: process.env.HTTP_PROXY,
		NO_PROXY: process.env.NO_PROXY,
		http_proxy: process.env.http_proxy,
		no_proxy: process.env.no_proxy,
	};
	t.after(() => {
		for (const [key, value] of Object.entries(previous)) {
			if (value === undefined) delete process.env[key];
			else process.env[key] = value;
		}
	});
	delete process.env.http_proxy;
	delete process.env.no_proxy;
	process.env.HTTP_PROXY = `http://127.0.0.1:${proxyPort}`;
	process.env.NO_PROXY = "";

	const destination = path.join(root, "asset.gz");
	await runtime.requestWithRedirects(
		`http://127.0.0.1:${targetPort}/asset`,
		destination,
		body.length,
	);
	assert.deepEqual(fs.readFileSync(destination), body);
	assert.equal(proxyRequests, 1);
});
