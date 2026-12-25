export type Profile = {
  id: string;
  displayName: string;
  family: string;
  default: boolean;
  imageURL: string;
  checksumURL: string;
  partitionTable: string;
  minDisk: number;
  minRam: number;
  notes: string[];
  variants?: { id: string; displayName: string; minDisk: number; shrink: boolean }[];
};

export type Params = {
  profileId: string;
  imageURL: string;
  checksumURL: string;
  localImagePath: string;
  imageName: string;
  description: string;
  caCertRoot: string;
  caCertCloud: string;
  dnsServers: string[];
  welcomeBanner: string;
  motdStyle: string;
  allowRootPasswordLogin: boolean;
  glanceProject: string;
  minDisk: number;
  minRam: number;
  cpuTrait: string;
  openEulerVariant: string;
  dryRun: boolean;
  pauseBetweenSteps: boolean;
};

export type StepState = {
  index: number;
  key: string;
  title: string;
  status: string;
  error?: string;
};

export type CheckResult = {
  name: string;
  ok: boolean;
  detail: string;
  skipped?: boolean;
};

export type GlanceCommands = {
  loadEnv: string;
  create: string;
  protectHint: string;
  protect: string;
};

export type RunState = {
  id: string;
  status: string;
  currentStep: number;
  dryRun: boolean;
  pauseBetween: boolean;
  params: Params;
  steps: StepState[];
  preflight?: CheckResult[];
  verdict?: { pass: boolean; message: string; reasons: string[]; hasKernel: boolean; hasWelcome: boolean };
  artifact: {
    rawPath?: string;
    virtualSize?: number;
    actualSize?: number;
    md5?: string;
    sha256?: string;
    screenshots?: string[];
    serialLog?: string;
  };
  glance?: GlanceCommands;
  ready: boolean;
  error?: string;
};
