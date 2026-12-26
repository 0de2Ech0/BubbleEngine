import { readFile } from "node:fs/promises"
import semver from "semver"

const minimum = (await readFile(new URL("./minimum.txt", import.meta.url), "utf8")).trim()

export async function accepted(version: string): Promise<boolean> {
    return semver.gte(version, minimum)
}
