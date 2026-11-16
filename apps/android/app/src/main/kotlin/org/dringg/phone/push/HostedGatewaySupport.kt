package org.dringg.phone.push

import android.content.Context
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.app.core.domain.Uuid
import org.dringg.phone.AppContainer
import org.dringg.phone.BuildConfig
import org.dringg.phone.DringgApplication

/** Composition seam shared by FCM and no-FCM builds. Injected test containers never inherit production enrollment. */
object HostedGatewaySupport {
    @Volatile private var owner: AppContainer? = null
    @Volatile private var controller: HostedGatewayController? = null

    @Synchronized
    fun initialize(context: Context, container: AppContainer) {
        if (!BuildConfig.FCM_ENABLED || owner === container) return
        val appContext = context.applicationContext
        val api = HostedGatewayHttpClient(BuildConfig.PUSH_GATEWAY_API_URL, BuildConfig.PUSH_GATEWAY_SIP_DOMAIN)
        val identity = HostedDeviceEnrollment.open(appContext)
        owner = container
        controller = HostedGatewayController(container, api, HostedGatewayVault.open(appContext), BuildConfig.PUSH_GATEWAY_SIP_DOMAIN,
            pushEnabled = { PushSupport.isEnabled(appContext) },
            enablePush = { PushSupport.setEnabled(appContext, true) },
            disablePush = { PushSupport.setEnabled(appContext, false) },
            currentToken = { PushSupport.tokenForEnrollment(appContext) },
            automaticEnrollment = { identity.enroll(api) }, clearEnrollmentIdentity = identity::clearBearer)
    }

    fun controllerFor(container: AppContainer): HostedGatewayController? = controller.takeIf { owner === container }
    fun route(config: AccountConfiguration): GatewayRoute? = controller?.route(config)
    fun isRouted(uuid: Uuid): Boolean = controller?.isRouted(uuid) == true
    fun pushToken(context: Context, token: String) {
        val current = (context.applicationContext as? DringgApplication)?.container ?: return
        if (owner === current) controller?.synchronizeToken(token)
    }
    fun pushDisabled(context: Context) {
        val current = (context.applicationContext as? DringgApplication)?.container ?: return
        if (owner === current) controller?.pushDisabled()
    }
}
