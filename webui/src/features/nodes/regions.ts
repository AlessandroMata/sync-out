import * as countries from "i18n-iso-countries";
import ptLocale from "i18n-iso-countries/langs/pt.json";

countries.registerLocale(ptLocale);

export interface RegionOption {
    code: string;
    name: string;
}

export const getAllRegions = (): RegionOption[] => {
    const names = countries.getNames("pt", { select: "official" });
    return Object.entries(names).map(([code, name]) => ({
        code,
        name: `${code} (${name})`,
    })).sort((a, b) => a.code.localeCompare(b.code));
};

export const getRegionName = (code: string): string | undefined => {
    return countries.getName(code, "pt", { select: "official" });
};
