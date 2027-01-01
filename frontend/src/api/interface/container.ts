import type { AI } from './ai';
import { ReqPage } from '.';

export namespace Container {
    export interface ContainerOperate {
        taskID: string;
        names: Array<string>;
        operation: string;
    }
    export interface ContainerRename {
        name: string;
        newName: string;
    }
    export interface ContainerCommit {
        containerID: string;
        containerName: string;
        newImageName: string;
        comment: string;
        author: string;
        pause: boolean;
        taskID: string;
    }
    export interface ContainerSearch extends ReqPage {
        name: string;
        state: string;
        filters: string;
        orderBy: string;
        order: string;
    }
    export interface ContainerStatus {
        created: number;
        running: number;
        paused: number;
        restarting: number;
        removing: number;
        exited: number;
        dead: number;

        containerCount: number;
        composeCount: number;
        composeTemplateCount: number;
        imageCount: number;
        networkCount: number;
        volumeCount: number;
        repoCount: number;

        containerUsage: number;
        containerReclaimable: number;
        imageUsage: number;
        imageReclaimable: number;
        volumeUsage: number;
        volumeReclaimable: number;
        buildCacheUsage: number;
        buildCacheReclaimable: number;
    }
    export interface ContainerOption {
        name: string;
        state: string;
    }
    export interface ContainerFileReq {
        containerID: string;
        path: string;
    }
    export interface ContainerFileInfo {
        name: string;
        path: string;
        isDir: boolean;
        isLink: boolean;
        linkTo: string;
        size: number;
        mode: string;
        modTime: string;
    }
    export interface ContainerFileContent {
        content: string;
        size: number;
        truncated: boolean;
        isBinary: boolean;
    }
    export interface ResourceLimit {
        cpu: number;
        memory: number;
    }
    export interface ContainerHelper {
        taskID: string;
        name: string;
        image: string;
        imageInput: boolean;
        forcePull: boolean;
        networks: Array<ContainerNetwork>;
        hostname: string;
        domainName: string;
        dns: Array<string>;
        cmdStr: string;
        entrypointStr: string;
        memoryItem: number;
        cmd: Array<string>;
        workingDir: string;
        user: string;
        openStdin: boolean;
        tty: boolean;
        entrypoint: Array<string>;
        publishAllPorts: boolean;
        exposedPorts: Array<Port>;
        nanoCPUs: number;
        gpu?: AI.ModelGPUConfig;
        gpuReadOnly?: boolean;
        cpuShares: number;
        blkioWeight?: number;
        memory: number;
        volumes: Array<Volume>;
        extraHosts: Array<ExtraHost>;
        privileged: boolean;
        autoRemove: boolean;
        labels: Array<string>;
        env: Array<string>;
        restartPolicy: string;
    }
    export interface ExtraHost {
        hostname: string;
        ip: string;
    }
    export interface ContainerUpgrade {
        taskID: string;
        names: Array<string>;
        image: string;
        forcePull: boolean;
    }
    export interface Port {
        host: string;
        hostIP: string;
        containerPort: string;
        hostPort: string;
        protocol: string;
    }
    export interface Volume {
        type: string;
        sourceDir: string;
        containerDir: string;
        mode: string;
    }
    export interface ContainerInfo {
        checkStatus?: string;
        sourceImage?: string;
        latestVersion?: string;
        targetImage?: string;
        hasUpdate?: boolean;
        containerID: string;
        name: string;
        imageName: string;
        createTime: string;
        state: string;
        runTime: string;
        network: Array<ContainerNetwork>;
        ports: Array<string>;
        isFromApp: boolean;
        isFromCompose: boolean;
        composeName?: string;

        hasLoad: boolean;
        cpuPercent: number;
        memoryPercent: number;
    }
    export interface ContainerNetwork {
        network: string;
        ipv4: string;
        ipv6: string;
        macAddr: string;
        links?: Array<string>;
        aliases?: Array<string>;
        driverOpts?: Record<string, string>;
        gwPriority?: number;
        linkLocalIPs?: Array<string>;
    }
    export interface ContainerItemStats {
        sizeRw: number;
        sizeRootFs: number;

        containerUsage: number;
        containerReclaimable: number;
        imageUsage: number;
        imageReclaimable: number;
        volumeUsage: number;
        volumeReclaimable: number;
        buildCacheUsage: number;
        buildCacheReclaimable: number;
    }
    export interface ContainerListStats {
        containerID: string;
        containerName: string;
        cpuTotalUsage: number;
        systemUsage: number;
        cpuPercent: number;
        percpuUsage: number;
        memoryCache: number;
        memoryUsage: number;
        memoryLimit: number;
        memoryPercent: number;
    }
    export interface ContainerStats {
        cpuPercent: number;
        memory: number;
        cache: number;
        ioRead: number;
        ioWrite: number;
        networkRX: number;
        networkTX: number;
        shotTime: Date;
    }
    export interface ContainerInspect {
        id: string;
        type: string;
        detail: string;
    }
    export interface ContainerPrune {
        pruneType: string;
        withTagAll: boolean;
    }
    export interface ContainerPruneReport {
        deletedNumber: number;
        spaceReclaimed: number;
    }
    export interface Options {
        option: string;
    }

    export interface ImageSearch extends ReqPage {
        name: string;
        orderBy: string;
        order: string;
    }
    export interface ImageInfo {
        description: string;
        isPinned: boolean;
        id: string;
        createdAt: Date;
        name: string;
        tags: Array<string>;
        size: string;
        isUsed: boolean;
    }
    export interface ImageBuild {
        taskID: string;
        from: string;
        name: string;
        dockerfile: string;
        tags: Array<string>;
        args: Array<string>;
    }
    export interface ImagePull {
        taskID: string;
        repoID: number;
        imageName: Array<string>;
    }
    export interface ImageTag {
        sourceID: string;
        tags: Array<string>;
    }
    export interface ImagePush {
        taskID: string;
        repoID: number;
        tagName: string;
    }
    export interface ImageLoad {
        taskID: string;
        paths: Array<string>;
    }
    export interface ImageSave {
        taskID: string;
        tagName: string;
        path: string;
        name: string;
    }

    export interface NetworkInfo {
        id: string;
        name: string;
        isSystem: boolean;
        labels: Array<string>;
        driver: string;
        ipamDriver: string;
        subnet: string;
        gateway: string;
        createdAt: string;
        attachable: string;
        expand: boolean;
    }
    export interface NetworkCreate {
        name: string;
        labels: Array<string>;
        options: Array<string>;
        driver: string;
        subnet: string;
        gateway: string;
        ipRange: string;
    }

    export interface VolumeInfo {
        name: string;
        labels: Array<string>;
        driver: string;
        mountpoint: string;
        createdAt: string;
    }
    export interface VolumeCreate {
        name: string;
        driver: string;
        options: Array<string>;
        labels: Array<string>;
    }

    export interface RepoCreate {
        name: string;
        downloadUrl: string;
        protocol: string;
        username: string;
        password: string;
        auth: boolean;
    }
    export interface RepoUpdate {
        id: number;
        downloadUrl: string;
        protocol: string;
        username: string;
        password: string;
        auth: boolean;
    }
    export interface RepoInfo {
        id: number;
        createdAt: Date;
        name: string;
        downloadUrl: string;
        protocol: string;
        username: string;
        password: string;
        auth: boolean;
    }
    export interface RepoOptions {
        id: number;
        name: string;
        downloadUrl: string;
    }

    export interface ComposeInfo {
        groupID: number;
        name: string;
        createdAt: string;
        createdBy: string;
        containerCount: number;
        runningCount: number;
        configFile: string;
        workdir: string;
        composeFileExists: boolean;
        isPinned: boolean;
        path: string;
        containers: Array<ComposeContainer>;
        expand: boolean;
        env: string;
    }
    export interface ComposeContainer {
        name: string;
        createTime: string;
        containerID: string;
        state: string;
    }
    export interface ComposeCreate {
        groupID?: number;
        taskID: string;
        name: string;
        dirName: string;
        from: string;
        file: string;
        path: string;
        template: number;
        env: string;
        forcePull: boolean;
    }
    export interface ComposeOperation {
        taskID?: string;
        forcePull?: boolean;
        build?: boolean;
        name: string;
        operation: string;
        path: string;
        withFile: boolean;
        force: boolean;
    }
    export interface ComposeUpdate {
        taskID: string;
        name: string;
        path: string;
        content: string;
        env: string;
        forcePull: boolean;
        createdBy: string;
    }
    export interface ComposePin {
        name: string;
        isPinned: boolean;
    }

    export interface TemplateCreate {
        name: string;
        description: string;
        content: string;
    }
    export interface TemplateUpdate {
        id: number;
        description: string;
        content: string;
    }
    export interface TemplateInfo {
        id: number;
        createdAt: Date;
        name: string;
        description: string;
        content: string;
    }

    export interface BatchDelete {
        taskID: string;
        names: Array<string>;
    }

    export interface DaemonJsonUpdateByFile {
        file: string;
    }
    export interface DockerStatus {
        isActive: boolean;
        isExist: boolean;
    }
    export interface DaemonJsonConf {
        debug?: boolean | null;
        debugRunning?: boolean | null;
        debugSupported?: boolean;
        logLevel?: string;
        swarmUnknown?: boolean;
        daemonService?: string;
        nvidia: boolean;
        nvidiaSupported: boolean;
        isSwarm: boolean;
        isExist: boolean;
        isActive: boolean;
        version: string;
        registryMirrors: Array<string>;
        insecureRegistries: Array<string>;
        liveRestore: boolean;
        iptables: boolean;
        cgroupDriver: string;

        ipv6: boolean;
        fixedCidrV6: string;
        ip6Tables: boolean;
        experimental: boolean;

        logMaxSize: string;
        logMaxFile: string;
    }

    export interface ContainerLogInfo {
        container: string;
        since: string;
        tail: number;
        containerType: string;
    }
}
