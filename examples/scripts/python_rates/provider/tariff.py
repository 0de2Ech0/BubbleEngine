"""The private, side-effect-free tariff. The Go host supplies the one file observation."""


def _charge(region, grams, ready):
    if region == 0:
        return 20 + grams // 100, "ok"
    if region == 2 and ready:
        return 22, "ok"
    if region == 6:
        return 7, "no_route"
    if region == 7:
        return 7, "canceled"
    if region == 8:
        return 7, "deadline"
    if region == 9:
        return 7, "permission"
    if region == 10:
        return -5, "ok"
    if region == 11:
        return 7, "busy_and_canceled"
    return 7, "busy"
