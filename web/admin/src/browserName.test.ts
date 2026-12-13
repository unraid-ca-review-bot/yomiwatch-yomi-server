import { afterEach, describe, expect, it } from "vitest";
import { browserName } from "./browserName";
import { setLang } from "./i18n";

afterEach(() => setLang("en"));

describe("browserName", () => {
  it("names the browser and the system from a User-Agent", () => {
    const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36";
    expect(browserName(mac)).toBe("Chrome on Mac");
    expect(browserName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0")).toBe("Edge on Windows");
    expect(browserName("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")).toBe("Firefox on Linux");
    expect(browserName("Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1")).toBe("Safari on iPhone");
    expect(browserName("Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Mobile Safari/537.36")).toBe("Chrome on Android");
  });

  it("keeps a name that is no User-Agent", () => {
    expect(browserName("iPhone 18 Pro")).toBe("iPhone 18 Pro");
    expect(browserName("Browser")).toBe("Browser");
  });

  it("follows the language", () => {
    setLang("nl");
    expect(browserName("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36")).toBe("Chrome op Mac");
  });
});
