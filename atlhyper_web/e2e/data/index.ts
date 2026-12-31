/** 假后端默认的全部内容（以管理员登录看到的）。用例里要别的情形时用 backend.on 换掉某一个接口 */
import type { Handlers } from "../support/routes";
import { aiData } from "./ai";
import { changesData } from "./changes";
import { environmentData } from "./environment";
import { errorsData } from "./errors";
import { incidentsData } from "./incidents";
import { infraData } from "./infra";
import { insightsData } from "./insights";
import { machinesData } from "./machines";
import { middlewareData } from "./middleware";
import { overviewData } from "./overview";
import { servicesData } from "./services";
import { sessionData } from "./session";
import { settingsData } from "./settings";
import { sloData } from "./slo";
import { sloKept } from "./slo-long";
import { telemetryData } from "./telemetry";

export const defaultData: Handlers = {
  ...sessionData,
  ...insightsData,
  ...incidentsData,
  ...changesData,
  ...servicesData,
  ...overviewData,
  ...environmentData,
  ...errorsData,
  ...telemetryData,
  ...infraData,
  ...machinesData,
  ...middlewareData,
  ...sloData,
  ...sloKept("week"),
  ...aiData,
  ...settingsData,
};
