import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
const require = createRequire(new URL('../frontend/package.json', import.meta.url))
const ts = require('typescript')
const src = await readFile(new URL('../frontend/src/utils/assetPort.ts', import.meta.url), 'utf8')
const code = ts.transpileModule(src, {compilerOptions: {module: ts.ModuleKind.ESNext}}).outputText
const {parseAssetPort: parse, nextAssetPort: next} = await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'))
for (const raw of ['', '0','65536','1e3','3.14',' 22','22 ','-22','+1','abc','123456','２２']) {
  assert.equal(parse(raw), null, raw)
}
for (const raw of ['1','22','3389','65535','0080']) assert.equal(parse(raw), Number(raw))
assert.equal(next('22','server','panel',false),'443')
assert.equal(next('443','panel','server',false),'22')
assert.equal(next('22','server','panel',true),'22')
assert.equal(next('2222','server','panel',false),'2222')
assert.equal(next('','panel','server',true),'')
console.log('PASS asset ports')
