package router

func commonGroups() []CommonRouter {
	return commonGroupsWithStoreSync(nil)
}

func commonGroupsWithStoreSync(syncCustomStore func(string) (bool, error)) []CommonRouter {
	return []CommonRouter{
		&VMRouter{},
		&DashboardRouter{},
		&HostRouter{},
		&ContainerRouter{},
		&LogRouter{},
		&FileRouter{},
		&ToolboxRouter{},
		&CronjobRouter{},
		&BackupRouter{},
		&SettingRouter{},
		&AppRouter{syncCustomStore: syncCustomStore},
		&WebsiteRouter{},
		&WebsiteDnsAccountRouter{},
		&WebsiteDnsRecordRouter{},
		&WebsiteAcmeAccountRouter{},
		&WebsiteSSLRouter{},
		&WebsiteTemplateRouter{},
		&DatabaseRouter{},
		&NginxRouter{},
		&RuntimeRouter{},
		&ProcessRouter{},
		&WebsiteCARouter{},
		&AIToolsRouter{},
		&GroupRouter{},
		&AlertRouter{},
		&RuntimeDiagnosticsRouter{},
	}
}
