import type { Decision } from "be:contract"
import { accepted } from "be:policy"

async function check(limit: number, batch: string): Promise<Decision> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 64) throw new Error("invalid batch")
    let count = 0
    for (const version of (batch ? batch.split(",") : []).slice(0, limit)) {
        if (!await accepted(version)) return [count, "old"]
        count++
    }
    return [count, "ok"]
}

console.error("batch/1")
const [count, code] = await check(Number(process.argv[2]), process.argv[3])
console.log(count, code)
