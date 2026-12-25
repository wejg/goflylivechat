new Vue({
    el: '#app',
    delimiters:["<{","}>"],
    data: {
        window:window,
        server:getWsBaseUrl()+"/ws_visitor",
        socket:null,
        msgList:[],
        warning:"",
        messageContent:"",
        guideExpanded:false,
        faqMode:APP_CHAT_ENABLED,
        faqQuestions:FAQ_QUESTIONS,
        faqExpanded:true,
        faqInitialized:false,
        faqReplyPending:false,
        faqWaitingRow:{},
        activeFaqId:'',
        supportPlatform:'',
        copiedMessageKey:'',
        topics:['连接问题','速度慢','购买与支付','其他问题'],
        topicHint:'',
        messageSaved:false,
        attachment:null,
        imageViewer:'',
        serviceKnown:false,
        aiMode:"",chatTitle:"正在连接...",
        visitor:{},
        face:[],
        showKfonline:false,
        serviceOpen:true,
        presenceVersion:0,
        socketClosed:false,
        pingTimer:null,
        sendDisabled:APP_CHAT_ENABLED,
        sessionFailed:false,
        showIconBtns:false,
        showFaceIcon:false,
        isIframe:false,
        kefuInfo:{},
        showLoadMore:false,
        historyRequest:0,
        historyLoading:false,
        historyReady:false,
        loadFailed:false,
        connectedOnce:false,
        hasNewer:false,
        listAtBottom:true,
        newerVersion:0,
        newerCursor:null,
        visibleMessageId:0,
        messages:{
            page:1,
            pagesize:15,
            list:[],
        },
    },
    computed:{
        supportStatus(){
            if(this.socketClosed || this.sessionFailed) return this.chatTitle;
            return this.aiMode==='ai' ? '客服在线' : this.chatTitle;
        },
        inlineBanner(){
            if(this.sessionFailed){
                return {type:'error',text:'客服会话已失效，请返回上一页重新进入',retry:false,actionText:''};
            }
            if(this.loadFailed){
                return {type:'error',text:'连接或消息加载失败，请检查网络后重试',retry:true,actionText:'重新加载'};
            }
            if(this.socketClosed){
                const ended=/已结束|已关闭/.test(this.chatTitle || '');
                return {type:'warning',text:this.chatTitle || '当前连接已断开',retry:!ended,actionText:'重新连接'};
            }
            return null;
        },
        quickReplies(){
            if(this.sessionFailed || this.socketClosed || this.faqReplyPending || !this.visibleMessages.length) return [];
            const last=this.visibleMessages[this.visibleMessages.length-1];
            if(!last || !last.is_kefu || this.isNotice(last) || last.imageOnly) return [];
            const text=this.plainMessageText(last).trim();
            if(!text || text==='这边只处理隈影相关的问题。' || /^(?:img|attachment)\[/.test(text)) return [];
            const isPrompt=/[？?]|还是|或者|哪(?:种|个|条|款|一步)|什么(?:情况|提示|设备|系统|网络)|卡在/.test(text);
            const quoted=[];
            const seen=new Set();
            const pattern=/“([^”\n]{2,28})”|"([^"\n]{2,28})"/g;
            let match;
            while((match=pattern.exec(text))!==null){
                const option=String(match[1] || match[2] || '').trim();
                if(!option || seen.has(option) || /https?:\/\/|\[已隐藏\]/.test(option)) continue;
                seen.add(option);
                quoted.push({label:option,text:option});
                if(quoted.length>=4) break;
            }
            if(isPrompt && quoted.length) return quoted;
            if(!isPrompt) return [];
            if(/断开.*(?:网页|网络|上网|能打开)/.test(text)){
                return [{label:'断开后网页正常',text:'断开后网页可以正常打开'},{label:'断开后也打不开',text:'断开后网页也打不开'}];
            }
            if(/(?:什么|哪款|哪种|用的).*(?:设备|手机|系统)|苹果还是安卓|iOS.*Android/i.test(text)){
                return [{label:'iPhone / iOS',text:'用的是 iPhone'},{label:'安卓手机',text:'用的是安卓手机'},{label:'电脑端',text:'用的是电脑端'}];
            }
            if(/Wi-?Fi.*(?:流量|移动数据)|(?:什么|哪种)网络/i.test(text)){
                return [{label:'使用 Wi-Fi',text:'当前用的是 Wi-Fi'},{label:'使用移动数据',text:'当前用的是手机流量'}];
            }
            if(/截图|报错画面|报错提示发/.test(text)){
                return [{label:'发送报错截图',action:'image'}];
            }
            return [];
        },
        composerStatus(){
            if(this.aiMode==='ai') return '';
            if(!this.messageSaved) return '';
            if(this.faqMode) return '消息已保存';
            return !this.showKfonline && !this.serviceOpen ? '留言已保存，客服将在服务时间查看' : '';
        },
        visibleMessages(){
            return this.faqMode ? this.msgList.filter(item=>item.auto_reply_type!=='offline') : this.msgList;
        },
        timeline(){
            return this.faqReplyPending && this.listAtBottom && !this.hasNewer
                ? [...this.visibleMessages,this.faqWaitingRow] : this.visibleMessages;
        },
    },
    methods: {
        toggleFaq(){
            this.faqInitialized=true;
            this.faqExpanded=!this.faqExpanded;
            if(!this.faqExpanded) this.activeFaqId='';
        },
        effectivePlatform(){
            if(this.supportPlatform) return this.supportPlatform;
            const ua=(typeof navigator!=='undefined' && navigator.userAgent) || '';
            if(/iPhone|iPad|iPod/i.test(ua)) return 'ios';
            if(/Android/i.test(ua)) return 'android';
            if(/Macintosh/i.test(ua)) return 'macos';
            return '';
        },
        faqAnswerFor(entry){
            if(!entry) return '';
            const platform=this.effectivePlatform();
            let raw=entry.answer || '';
            if((platform==='ios' || platform==='macos') && entry.apple_answer) raw=entry.apple_answer;
            else if(platform==='android' && entry.android_answer) raw=entry.android_answer;
            return this.renderBubbleContent(raw,true);
        },
        onFaqSelect(entry){
            if(!entry) return;
            if(this.aiMode==='human'){
                this.activeFaqId=this.activeFaqId===entry.id ? '' : entry.id;
                return;
            }
            this.activeFaqId='';
            this.askFaq(entry.id);
        },
        renderBubbleContent(raw,isAgent){
            if(isAgent && typeof formatSupportContent==='function') return formatSupportContent(raw);
            return replaceContent(raw);
        },
        plainMessageText(item){
            if(!item) return '';
            if(typeof item.rawContent==='string') return item.rawContent;
            return String(item.content || '').replace(/<br\s*\/?>/gi,'\n').replace(/<\/div>\s*<div[^>]*>/gi,'\n').replace(/<[^>]*>/g,'');
        },
        hasCustomAgentAvatar(item){
            return !!(item && item.avator && String(item.avator).indexOf('/static/avatars/')===0 && !item.avatarBroken);
        },
        isLatestAgentReply(item){
            const list=this.visibleMessages;
            return !!(list.length && list[list.length-1]===item && item.is_kefu && !this.isNotice(item));
        },
        canCopyMessage(item){
            if(!item || !item.is_kefu || this.isNotice(item) || item.imageOnly) return false;
            const plain=this.plainMessageText(item).trim();
            return plain.length>=18 && !/^(?:img|attachment)\[/.test(plain);
        },
        messageCopyKey(item){
            return String((item && (item.id || item.time)) || '');
        },
        copyMessage(item){
            const plain=this.plainMessageText(item).trim();
            if(!plain) return;
            const done=()=>{
                clearTimeout(this._copyTimer);
                this.copiedMessageKey=this.messageCopyKey(item);
                this._copyTimer=setTimeout(()=>{this.copiedMessageKey='';},1800);
            };
            if(typeof navigator!=='undefined' && navigator.clipboard && typeof navigator.clipboard.writeText==='function'){
                navigator.clipboard.writeText(plain).then(done).catch(()=>{if(typeof copyText==='function' && copyText(plain)) done();});
                return;
            }
            if(typeof copyText==='function' && copyText(plain)) done();
        },
        pickQuickReply(option){
            if(!option || this.sessionFailed || this.socketClosed) return;
            if(option.action==='image'){this.uploadImg();return;}
            if(this.sendDisabled || (this.attachment && this.attachment.uploading)) return;
            const value=String(option.text || option.label || '').trim();
            if(!value) return;
            if(this.messageContent.trim()){
                const sep=/[\s，,。：:；;]$/.test(this.messageContent) ? '' : '，';
                this.messageContent=(this.messageContent+sep+value).slice(0,1000);
                this.$nextTick(()=>{if(this.$refs.composer) this.$refs.composer.focus();});
                return;
            }
            if(this.sendMessage(this.outgoingMessage(value,false)) && this.faqMode){
                this.$refs.composer.blur();
            }
        },
        retryConnection(){
            if(this.sessionFailed) return;
            this.loadFailed=false;
            this.socketClosed=false;
            if(!this.visitor || !this.visitor.visitor_id){
                if(APP_CHAT_ENABLED) window.chatSession=window.requestChatSession();
                this.getUserInfo();
                return;
            }
            this.sendDisabled=false;
            this.chatTitle='正在重新连接…';
            this.getHistoryMessage();
            this.initConn();
        },
        showWarning({message}){
            clearTimeout(this._warningTimer);
            this.warning=message;
            this._warningTimer=setTimeout(()=>{this.warning="";},3000);
        },
        askFaq(id){
            const entry=this.faqQuestions.find(question=>question.id===id);
            if(!this.faqMode || !entry || this.faqReplyPending) return;
            const failed=this.msgList.find(item=>item.failed && item.faqId===id && item.visitor_id===this.visitor.visitor_id);
            if(this.sendMessage(failed || this.outgoingMessage(entry.question,false,id))){
                this.$refs.composer.blur();
            }
        },
        setAgentPresence(online,name,serviceOpen){
            this.presenceVersion++;
            const hoursChanged=typeof serviceOpen==='boolean' && this.serviceOpen!==serviceOpen;
            if(typeof serviceOpen==='boolean'){this.serviceOpen=serviceOpen;this.serviceKnown=true;}
            const changed=this.showKfonline!==online;
            this.showKfonline=online;
            if(changed || hoursChanged || name || this.chatTitle==='正在连接...' || this.chatTitle==='已连接，正在获取客服状态…'){
                this.chatTitle=online ? '客服在线' : this.faqMode ? '客服离线，可留言' : !this.serviceOpen ? '当前休息 · 10:00–18:00（北京时间）' : '客服暂未在线，可以留言';
            }
        },
        guidanceText(){
            if(this.aiMode==='ai') return '请描述遇到的问题，也可以补充设备型号和报错提示。';
            if(this.showKfonline) return this.kefuInfo.welcome || '描述遇到的问题，也可以附上截图，方便客服了解情况。';
            if(!this.serviceKnown) return '请描述遇到的问题，也可以附上截图。';
            if(!this.serviceOpen) return '当前为非服务时间。请描述问题并附上截图，客服将在服务时间查看留言。';
            return '客服暂未在线。你可以先留言，说明问题和出现时间。';
        },
        selectTopic(topic){
            const hints={'连接问题':'请补充使用的设备、出现问题的时间，以及错误截图。','速度慢':'请补充使用的网络、所选线路，以及大约出现问题的时间。','购买与支付':'请描述购买或支付问题；如有截图，请遮挡支付账号等敏感信息。','其他问题':'请描述具体问题，以及希望我们帮助处理的内容。'};
            this.topicHint=hints[topic] || hints['其他问题'];
            if(!this.messageContent.trim()) this.messageContent=topic+'：';
            this.$nextTick(()=>{if(this.$refs.composer) this.$refs.composer.focus();});
        },
        messageDate(item){
            return new Date(String(item.time || '').replace(' ','T'));
        },
        messageTime(item){
            const date=this.messageDate(item);
            if(!Number.isFinite(date.getTime())) return '';
            const previous=this.msgList[this.msgList.indexOf(item)-1];
            const before=previous && this.messageDate(previous);
            if(before && date.toDateString()===before.toDateString() && date-before>=0 && date-before<300000) return '';
            const now=new Date(),yesterday=new Date(now.getFullYear(),now.getMonth(),now.getDate()-1);
            const day=date.toDateString()===now.toDateString() ? '' : date.toDateString()===yesterday.toDateString() ? '昨天 ' : (date.getFullYear()===now.getFullYear() ? '' : date.getFullYear()+'年')+(date.getMonth()+1)+'月'+date.getDate()+'日 ';
            return day+this.digit(date.getHours())+':'+this.digit(date.getMinutes());
        },
        isNotice(item){
            return item.auto_reply_type==='offline';
        },
        isConsecutive(item){
            const previous=this.msgList[this.msgList.indexOf(item)-1];
            return previous && !this.isNotice(previous) && !this.isNotice(item) && previous.is_kefu===item.is_kefu && !this.messageTime(item);
        },
        onComposerKeydown(event){
            if(event.key!=='Enter' || event.isComposing || event.keyCode===229 || event.shiftKey) return;
            if(window.matchMedia('(pointer:fine)').matches){event.preventDefault();this.chatToUser();}
        },
        resizeComposer(){
            const input=this.$refs.composer;
            if(!input) return;
            input.style.height='auto';
            input.style.height=Math.min(input.scrollHeight,108)+'px';
        },
        syncViewport(){
            const viewport=window.visualViewport;
            if(!viewport || viewport.scale!==1) return;
            this.$el.style.setProperty('--chat-viewport',viewport.height+'px');
            this.$el.style.setProperty('--chat-offset',viewport.offsetTop+'px');
            this.$el.classList.toggle('keyboard-open',window.innerHeight-viewport.height>120);
        },
        initConn:function() {
            if(APP_CHAT_ENABLED && this.sessionFailed) return;
            if(this.socket) this.socket.close();
            let socket = new ChatSocket(this.server+"?visitor_id="+encodeURIComponent(this.visitor.visitor_id)+"&sync=1");
            this.socket = socket
            this.socket.onmessage = (event) => this.OnMessage(event);
            this.socket.onopen = () => this.OnOpen();
            this.socket.onconnecting = () => {
                if(this.sessionFailed || this.socketClosed) return;
                this.setAgentPresence(false);
                this.chatTitle='实时连接中断，正在重连…';
            };
            this.socket.onclose = (event) => {
                if(APP_CHAT_ENABLED && event && event.code === 4001) { this.sessionExpired(); return; }
                this.OnClose();
            };
            this.ping();
        },
        OnOpen:function() {
            if(this.connectedOnce || !this.historyRequest){
                this.messages.page=1;
                this.showLoadMore=true;
                this.historyLoading=false;
                this.getHistoryMessage();
            }
            this.connectedOnce=true;
            this.aiMode='';
            this.chatTitle='已连接，正在获取客服状态…';
            this.socketClosed=false;
            this.getNotice();
        },
        OnMessage:function(e) {
            this.socketClosed=false;
            const redata = JSON.parse(e.data);
            if(redata.type==='aiEnabled'){
                if(!this.aiMode || this.aiMode==='ai') this.aiMode=redata.data?'ai':'';
                return;
            }
            if(redata.type==='aiState'){this.aiMode=redata.data || '';return;}
            if(redata.type==='historySync'){
                this._syncID=redata.data;
                this.checkHistoryGap();
                return;
            }
            if(redata.type==='pong' && redata.data && typeof redata.data.online==='boolean'){
                this.setAgentPresence(redata.data.online,undefined,redata.data.service_open);
            }
            if (redata.type == "kfOnline") {
                let msg = redata.data
                this.visitor.to_id=msg.id;
                this.setAgentPresence(true,msg.name,msg.service_open);
                this.scrollBottom();
            }
            if (redata.type == "transfer") {
                var kefuId = redata.data
                if(!kefuId){
                    return;
                }
                this.visitor.to_id=kefuId;
                KEFU_ID=kefuId;
                this.setAgentPresence(false);
                this.getNotice();
            }
            if (redata.type == "notice") {
                let msg = redata.data
                if(!msg){
                    return;
                }
                this.chatTitle=msg
                this.showTitle(this.chatTitle);
                this.scrollBottom();
            }
            if (redata.type == "message") {
                const msg=redata.data;
                if(msg.id) this.visitor.to_id=msg.id;
                if(!this.receiveChatMessage(msg,true)) return;
            }
            if (redata.type == "close") {
                this.setAgentPresence(false);
                this.socketClosed=true;
                this.chatTitle="会话已结束";
                this.showTitle(this.chatTitle);
                this.scrollBottom();
                this.socket.close();
            }
            if (redata.type == "force_close") {
                this.setAgentPresence(false);
                this.chatTitle="客服已结束会话";
                this.showTitle(this.chatTitle);
                this.scrollBottom();
                this.socket.close();
                this.socketClosed=true;
            }
            if (redata.type == "auto_close") {
                this.setAgentPresence(false);
                this.chatTitle="因长时间无回应，会话已关闭";
                this.showTitle(this.chatTitle);
                this.scrollBottom();
                this.socket.close();
                this.socketClosed=true;
            }
            window.parent.postMessage(redata,"*");
        },
        receiveChatMessage(msg,fromSocket){
            if(this.faqMode && msg.auto_reply_type==='offline') return false;
            if(msg.message_id && this.msgList.some(message=>message.id==msg.message_id)) return false;
            const content={
                avator:msg.avator,name:msg.name,rawContent:String(msg.content || ''),
                content:this.renderBubbleContent(msg.content,true),
                imageOnly:this.isImageContent(msg.content),is_kefu:true,time:msg.time,
                id:msg.message_id,auto_reply_type:msg.auto_reply_type || '',avatarBroken:false,
            };
            if(this.listAtBottom && !this.hasNewer){
                if(fromSocket) this.newerCursor=Math.max(this.newerCursor || 0,content.id || 0);
                this.msgList.push(content);this.sortMessages();this.trimMessages();this.scrollBottom();
            }else{this.hasNewer=true;this.newerVersion++;}
            if(fromSocket){
                notify(msg.name,{body:msg.content,icon:'/static/images/4.jpg'},notification=>{
                    window.focus();notification.close();
                });
                flashTitle();
                this.alertSound();
            }
            return true;
        },
        chatToUser:function() {
            if(this.sendDisabled || (this.attachment && this.attachment.uploading)) return;
            const raw=this.messageContent.trim();
            if(!raw){this.messageContent='';return;}
            if(raw.length>1000){this.showWarning({message:'消息不能超过 1000 字',type:'warning'});return;}
            this.messageContent=raw;
            const failed=this.msgList.find(item=>item.failed && !item.attachment && !item.faqId && item.rawContent===raw && item.visitor_id===this.visitor.visitor_id);
            if(this.sendMessage(failed || this.outgoingMessage(raw,false)) && this.faqMode){
                this.$refs.composer.blur();
            }
        },
        isImageContent(raw){return /^img\[[^\]]+\]$/.test(String(raw || '').trim());},
        outgoingMessage(raw,attachment,faqId){
            return {client_message_id:Date.now()+'-'+Math.random().toString(36).slice(2),
                visitor_id:this.visitor.visitor_id,rawContent:raw,attachment:!!attachment,faqId,
                avator:this.visitor.avator,name:this.visitor.name,content:replaceContent(raw),
                is_kefu:false,time:this.getNowDate(),sending:false,failed:false,error:'',id:0,
                preview:'',imageWidth:150,imageHeight:150,imageOnly:this.isImageContent(raw)};
        },
        retryMessage(item){
            if(!item.failed || item.visitor_id!==this.visitor.visitor_id) return;
            this.sendMessage(item);
        },
        sendMessage(item){
            if(this.sendDisabled || this.sessionFailed || (item.faqId && this.faqReplyPending) || (this.attachment && this.attachment.uploading)) return;
            if(this.socketClosed){this.showWarning({message:'连接已关闭，请重新进入客服',type:'warning'});return;}
            if(!this.msgList.includes(item) && this.msgList.filter(message=>message.failed || message.sending).length>=200){
                this.showWarning({message:'未发送消息较多，请先重试已有消息',type:'warning'});return;
            }
            if(this.hasNewer || !this.listAtBottom) this.showLatestMessages();
            this.sendDisabled=true;
            this.messageSaved=false;
            item.sending=true;item.failed=false;item.error='';
            if(!this.msgList.includes(item)) this.msgList.push(item);
            this.trimMessages();this.scrollBottom();
            let sent=false;
            const data={type:'visitor',content:item.rawContent,client_message_id:item.client_message_id,from_id:item.visitor_id,to_id:this.visitor.to_id};
            if(item.faqId) data.faq_id=item.faqId;
            $.ajax({url:'/2/message',type:'post',timeout:15000,data,headers:{token:this.visitor.token||''},
                success:res=>{
                    if(item.visitor_id!==this.visitor.visitor_id || item.id) return;
                    if(res.code!==200 || !res.result || !res.result.message_id){
                        item.error=res.msg || '发送失败';
                        this.showWarning({message:item.error,type:'error'});return;
                    }
                    sent=true;item.sending=false;item.failed=false;item.id=res.result.message_id;
                    this.msgList=this.msgList.filter(message=>message===item || message.id!==item.id);
                    this.sortMessages();
                    if(!item.attachment && !item.faqId && this.messageContent===item.rawContent){this.messageContent='';this.topicHint='';}
                    this.messageSaved=!item.faqId;
                    this.sendSound();
                    const reply=res.result.auto_reply;
                    if(reply){
                        this.faqReplyPending=true;
                        this.scrollBottom();
                        this._faqReplyTimer=setTimeout(()=>{
                            this.faqReplyPending=false;
                            if(!this.sessionFailed && this.visitor.visitor_id===item.visitor_id){
                                this.receiveChatMessage(reply,false);
                            }
                        },850);
                    }
                },
                error:()=>{if(!item.id && item.visitor_id===this.visitor.visitor_id){item.error='发送失败，请重试';this.showWarning({message:item.error,type:'error'});}},
                complete:()=>{
                    if(item.visitor_id!==this.visitor.visitor_id) return;
                    this.sendDisabled=this.sessionFailed;
                    if(!sent && !item.id){item.sending=false;item.failed=true;this.sortMessages();}
                }
            });
            return true;
        },
        OnClose:function() {
            this.setAgentPresence(false);
            if(!this.socketClosed && !this.sessionFailed){this.chatTitle='连接中断，正在重连…';}
            if(APP_CHAT_ENABLED && !this.sessionFailed && !this.socketClosed && !this._checkingSession){
                this._checkingSession=true;
                $.ajax({url:'/visitor/session',type:'GET',timeout:12000,complete:()=>{this._checkingSession=false;},error:xhr=>{
                    if(xhr.status===401 || xhr.status===403) this.sessionExpired();
                }});
            }
        },
        sessionExpired:function(){
            if(this.sessionFailed) return;
            this.clearAttachment();
            this.setAgentPresence(false);
            this.sessionFailed=true;
            this.sendDisabled=true;
            this.socketClosed=true;
            this.chatTitle="客服会话已失效，请返回 App 重新进入";
            if(this.socket) this.socket.close();
            if(this.pingTimer) clearInterval(this.pingTimer);
            window.dispatchEvent(new CustomEvent('support-session-expired'));
            if(window.GoFlySupport && typeof window.GoFlySupport.postMessage==='function') {
                window.GoFlySupport.postMessage(JSON.stringify({type:'support_session_expired'}));
            }
        },
        getAppSession(){
            const request=window.chatSession;
            window.chatSession=null;
            request.then(res=>{
                if(this._isDestroyed || this.sessionFailed) return;
                if(res.code===401 || res.code===403){ this.sessionExpired(); return; }
                if(res.code!==200 || !res.result?.visitor_id){
                    this.loadFailed=true;
                    this.chatTitle='连接失败，请返回后重试';
                    return;
                }
                window.requestChatSession=null;
                this.visitor=res.result;
                if(typeof res.support_platform==='string') this.supportPlatform=res.support_platform;
                KEFU_ID=this.visitor.to_id;
                this.sendDisabled=false;
                if(this.faqMode) this.historyReady=true;
                this.getHistoryMessage();
                this.initConn();
            });
        },
        // A message may arrive between the history snapshot and socket registration.
        checkHistoryGap(){
            if(this.historyLoading || !this._syncID || this.sessionFailed) return;
            const id=this._syncID;
            this._syncID=0;
            if(id<=(this._historyThrough || 0)) return;
            if(!this.listAtBottom){ this.hasNewer=true; return; }
            this.showLatestMessages();
        },
        getUserInfo:function(){
            if(APP_CHAT_ENABLED){this.getAppSession();return;}
            let obj=this.getCache("visitor_"+KEFU_ID);
            var visitor_id=INITIAL_VISITOR_ID;
            var to_id=KEFU_ID;
            if(!visitor_id && obj){
                visitor_id=obj.visitor_id;
            }
            this.sendDisabled=true;
            var extra=getQuery("extra");
            if(!extra && (INITIAL_VISITOR_NAME || INITIAL_VISITOR_AVATAR)){
                var extraObj={visitorName:INITIAL_VISITOR_NAME,visitorAvatar:INITIAL_VISITOR_AVATAR};
                extra=btoa(unescape(encodeURIComponent(JSON.stringify(extraObj)))).replace(/=+$/, "");
            }
            const failed=msg=>{
                this.loadFailed=true;
                this.chatTitle=msg || '连接失败，请刷新后重试';
            };
            $.ajax({
                url:'/visitor_login',type:'POST',timeout:12000,
                data:{visitor_id,refer:REFER,to_id,extra},
                success:res=>{
                    if(this._isDestroyed) return;
                    if(res?.code!==200 || !res.result?.visitor_id){failed(res?.msg);return;}
                    this.visitor=res.result;
                    this.setCache("visitor_"+KEFU_ID,res.result);
                    this.sendDisabled=false;
                    this.getHistoryMessage();
                    this.initConn();
                },
                error:()=>failed()
            });
        },
        getHistoryMessage:function(direction){
            if(this.historyLoading){ return; }
            this.historyLoading=true;
            const request=++this.historyRequest;
            const page=this.historyPage(this.visitor.visitor_id,direction);
            const {params,latest}=page;
            let loaded=false;
            $.ajax({
                url:"/2/messagesPages",
                type:"get",
                timeout:12000,
                data:params,
                // 访客 token 由 /visitor_login 下发，用来证明「我就是这个访客」。
                headers:{"token":this.visitor.token||""},
                success:res=>{
                    if(res.code!=200 || request!=this.historyRequest || params.visitor_id!=this.visitor.visitor_id){
                        return;
                    }
                    loaded=true;
                    if(latest){
                        this.historyReady=true;
                        if(this.faqMode && !this.faqInitialized){
                            this.faqExpanded=res.result.list.length===0;
                            this.faqInitialized=true;
                        }
                        this._historyThrough=res.result.list[0]?.id || 0;
                        this.loadFailed=false;
                    }
                    for(const row of res.result.list){
                        if(row.mes_type!=='visitor' || !row.client_message_id) continue;
                        const item=this.msgList.find(m=>(m.failed || m.sending) && m.visitor_id===row.visitor_id && m.client_message_id===row.client_message_id);
                        if(!item) continue;
                        item.id=row.id;
                        item.time=row.create_time;
                        item.sending=item.failed=false;
                        item.error='';
                        if(!item.attachment && !item.faqId && this.messageContent===item.rawContent) this.messageContent='';
                    }
                    this.mergeHistory(page,res.result.list);
                },
                complete:()=>{
                    if(request==this.historyRequest){
                        this.historyLoading=false;
                        this.checkHistoryGap();
                        if(!loaded && latest){
                            this.showLoadMore=true;
                            if(!this.historyReady) this.loadFailed=true;
                        }
                    }
                }
            });
        },
        ...ChatWindow.historyMethods,
        formatHistoryItem(item){
            item.rawContent=String(item.content || '');
            item.imageOnly=this.isImageContent(item.rawContent);
            item.avatarBroken=false;
            item.content=this.renderBubbleContent(item.rawContent,item.is_kefu);
        },
        onListPosition(position){
            this.listAtBottom=position.bottom;
        },
        getNowDate : function() {
            return new Date().toISOString();
        },
        digit : function (num) {
            return num < 10 ? '0' + (num | 0) : num;
        },
        setCache(key,obj){
            try {
                localStorage.setItem(key,JSON.stringify({visitor_id:obj.visitor_id}));
            } catch (_) { /* Storage is optional in embedded browsers. */ }
        },
        getCache(key){
            try {
                return JSON.parse(localStorage.getItem(key));
            } catch (_) { return null; }
        },
        getNotice : function (){
            let _this=this;
            const version=this.presenceVersion,agent=KEFU_ID;
            $.get("/notice?kefu_id="+encodeURIComponent(KEFU_ID),function(res) {
                var code=res.code;
                if(code!=200 || agent!==KEFU_ID) return;
                _this.kefuInfo=res.result;
                if(version===_this.presenceVersion && !_this.sessionFailed && !_this.socketClosed){
                    _this.setAgentPresence(_this.kefuInfo.online===true,_this.kefuInfo.nickname || '客服',_this.kefuInfo.service_open);
                }
            });
        },
        initCss:function(){
            var _this=this;
            $(function () {
                const names=['微笑','开心','大笑','眨眼','喜欢','亲亲','期待','思考','惊讶','难过','流泪','哭泣','生气','尴尬','汗','睡觉','酷','庆祝','抱抱','感谢','赞','加油','好的','胜利','鼓掌','握手','挥手','爱心','心动','鲜花','礼物','蛋糕'];
                _this.face=Array.from('😊😄😂😉😍😘🤩🤔😮😔😢😭😠😅😓😴😎🥳🤗🙏👍💪👌✌👏🤝👋❤💕🌷🎁🎂', (emoji,index)=>({emoji:emoji,name:names[index]}));
            });
        },
        ping:function(){
            let _this=this;
            let mes = {type:"ping", data:"visitor:"+_this.visitor.visitor_id};
            if(this.pingTimer){
                clearInterval(this.pingTimer);
            }
            this.pingTimer=setInterval(function () {
                if(_this.socket && _this.socket.readyState === WebSocket.OPEN){
                    _this.socket.send(JSON.stringify(mes));
                }
            },10000);
        },
        resumeConnection(){
            clearFlashTitle();
            window.parent.postMessage({type:"focus"},"*");
            if(!this.socketClosed && !this.sessionFailed) this.socket?.connect();
        },
        pageClick(){
            clearFlashTitle();
            window.parent.postMessage({type:"focus"},"*");
            this.showFaceIcon=false;
            this.showIconBtns=false;
        },
        faceIconClick:function(index){
            const token=this.face[index].emoji;
            if(this.messageContent.length+token.length>1000) return;
            this.messageContent+=token;
        },
        uploadImg(){this.$refs.imagePicker.click();},
        uploadFile(){this.$refs.filePicker.click();},
        attachmentChosen(event,image){
            this.selectAttachment(event.target.files && event.target.files[0],image);
            event.target.value='';
        },
        selectAttachment(file,image){
            if(!file || this.sessionFailed) return;
            if(this.attachment){this.showWarning({message:'请先发送或取消当前附件',type:'warning'});return;}
            const imageTypes=['image/jpeg','image/png','image/jpg','image/gif'];
            const extensions=['png','jpg','jpeg','gif','webp','pdf','txt','csv','doc','docx','xls','xlsx','ppt','pptx','zip','rar','7z','mp3','mp4'];
            const ext=String(file.name || '').split('.').pop().toLowerCase();
            if((image && !imageTypes.includes(file.type)) || (!image && !extensions.includes(ext))){this.showWarning({message:'不支持此文件类型',type:'warning'});return;}
            const maxSize=(image ? 10 : 20)*1024*1024;
            if(file.size>maxSize){this.showWarning({message:image ? '图片不能超过 10MB' : '文件不能超过 20MB',type:'warning'});return;}
            this.attachment={file,image,preview:image ? URL.createObjectURL(file) : '',imageWidth:150,imageHeight:150,uploading:false,progress:0,error:'',uploadedContent:''};
            this.messageSaved=false;
            this.showIconBtns=false;this.showFaceIcon=false;
        },
        clearAttachment(){
            const item=this.attachment;
            if(!item) return;
            this.attachment=null;
            if(this._uploadRequest){this._uploadRequest.abort();this._uploadRequest=null;}
            if(this.imageViewer===item.preview) this.closeImage();
            if(item.preview) URL.revokeObjectURL(item.preview);
        },
        attachmentPreviewLoaded(event){
            const item=this.attachment,image=event.target;
            if(!item || image.src!==item.preview || !image.naturalWidth || !image.naturalHeight) return;
            const scale=Math.min(180/image.naturalWidth,300/image.naturalHeight,1);
            item.imageWidth=Math.max(1,Math.round(image.naturalWidth*scale));
            item.imageHeight=Math.max(1,Math.round(image.naturalHeight*scale));
        },
        releaseMessagePreviews(){
            if(!this._messagePreviews?.size) return;
            // Older images can use the uploaded URL already stored in the message.
            let budget=20*1024*1024;
            const used=new Set([this.imageViewer]);
            for(let i=this.msgList.length-1;i>=0;i--){
                const message=this.msgList[i];
                if(!message.preview) continue;
                if(message.previewSize>budget){message.preview='';continue;}
                budget-=message.previewSize || 0;
                used.add(message.preview);
            }
            for(const url of this._messagePreviews){
                if(!used.has(url)){URL.revokeObjectURL(url);this._messagePreviews.delete(url);}
            }
        },
        fileSize(bytes){return bytes<1024*1024 ? Math.ceil(bytes/1024)+' KB' : (bytes/(1024*1024)).toFixed(1)+' MB';},
        confirmAttachment(){
            const item=this.attachment;
            if(!item || item.uploading || this.sendDisabled || this.sessionFailed) return;
            if(this.socketClosed){this.showWarning({message:'连接已关闭，请重新进入客服',type:'warning'});return;}
            if(item.uploadedContent){
                const message=this.outgoingMessage(item.uploadedContent,true);
                message.preview=item.preview;message.previewSize=item.file.size;
                message.imageWidth=item.imageWidth;message.imageHeight=item.imageHeight;
                if(this.sendMessage(message)){
                    if(item.preview){
                        if(!this._messagePreviews) this._messagePreviews=new Set();
                        this._messagePreviews.add(item.preview);
                        item.preview='';
                    }
                    this.clearAttachment();
                }
                return;
            }
            item.uploading=true;item.error='';item.progress=0;
            const form=new FormData();form.append(item.image ? 'imgfile' : 'realfile',item.file);
            if(APP_CHAT_ENABLED) form.append('visitor_id',this.visitor.visitor_id);
            const visitor=this.visitor.visitor_id;
            this._uploadRequest=$.ajax({url:item.image ? '/uploadimg' : '/uploadfile',type:'post',timeout:120000,
                data:form,headers:{token:this.visitor.token||''},contentType:false,processData:false,dataType:'json',
                xhr:()=>{
                    const xhr=new XMLHttpRequest();
                    xhr.upload.addEventListener('progress',event=>{if(event.lengthComputable && this.attachment===item) item.progress=Math.round(event.loaded/event.total*100);});
                    return xhr;
                },
                success:res=>{
                    if(this.attachment!==item || visitor!==this.visitor.visitor_id || this.sessionFailed) return;
                    if(res.code!==200 || !res.result || !res.result.path){item.error=res.msg || '上传失败，请重试';return;}
                    const result=res.result;
                    item.uploadedContent=item.image ? 'img[/'+result.path+']' : 'attachment['+JSON.stringify({name:result.name,ext:result.ext,size:result.size,path:'/'+result.path})+']';
                    this._uploadRequest=null;item.uploading=false;
                    this.confirmAttachment();
                },
                error:()=>{if(this.attachment===item) item.error='上传失败，请重试';},
                complete:()=>{if(this.attachment===item){item.uploading=false;this._uploadRequest=null;}}
            });
        },
        onPasteUpload(event){
            const items=event.clipboardData && event.clipboardData.items;
            if(!items) return;
            for(const item of items){
                if(item.type.indexOf('image/')===0){event.preventDefault();this.selectAttachment(item.getAsFile(),true);return;}
            }
        },
        onMessageClick(event){
            const target=event.target;
            if(target.tagName==='IMG' && !target.hasAttribute('alt') && !target.closest('.productCard')){
                event.preventDefault();event.stopPropagation();this.openImage(target.src);
            }
        },
        onMessageKeydown(event){if(event.key==='Enter' || event.key===' '){this.onMessageClick(event);}},
        openImage(src){
            this._imageFocus=document.activeElement;
            this.imageViewer=src;
            this.$nextTick(()=>{if(this.$refs.imageClose) this.$refs.imageClose.focus();});
        },
        closeImage(){
            this.imageViewer='';
            if(this._imageFocus && this._imageFocus.isConnected) this._imageFocus.focus();
            this._imageFocus=null;
        },
        alertSound:function(){
            alertSound("chatMessageAudio",'/static/images/alert2.ogg');
        },
        sendSound:function(){
            alertSound("chatMessageSendAudio",'/static/images/sent.ogg');
        },
        showTitle:function(title){
            this.chatTitle=title;
            this.scrollBottom();
        },
    },
    watch:{
        messageContent(){if(this.messageContent) this.messageSaved=false;this.$nextTick(this.resizeComposer);},
        msgList(){this.releaseMessagePreviews();},
        imageViewer(){this.releaseMessagePreviews();},
    },
    mounted:function() {
        document.getElementById('chat-loading')?.remove();
        document.body.addEventListener('click',this.pageClick);
        window.addEventListener('focus',this.resumeConnection);
        window.addEventListener('online',this.resumeConnection);
        document.addEventListener('paste', this.onPasteUpload);
        this.syncViewport();
        if(window.visualViewport){
            window.visualViewport.addEventListener('resize',this.syncViewport);
            window.visualViewport.addEventListener('scroll',this.syncViewport);
        }
    },
        beforeDestroy:function(){
        clearTimeout(this._faqReplyTimer);
        clearTimeout(this._warningTimer);
        clearTimeout(this._copyTimer);
        clearFlashTitle();
        document.body.removeEventListener('click',this.pageClick);
        window.removeEventListener('focus',this.resumeConnection);
        window.removeEventListener('online',this.resumeConnection);
        $(document).off('ajaxError.chatVisitor');
        document.removeEventListener('paste',this.onPasteUpload);
        this.clearAttachment();
        if(this._messagePreviews){for(const url of this._messagePreviews) URL.revokeObjectURL(url);this._messagePreviews.clear();}
        if(window.visualViewport){
            window.visualViewport.removeEventListener('resize',this.syncViewport);
            window.visualViewport.removeEventListener('scroll',this.syncViewport);
        }
        if(this.pingTimer){ clearInterval(this.pingTimer); }
        if(this.socket){ this.socket.close(); }
    },
    created: function () {
        if(APP_CHAT_ENABLED){
            $(document).on("ajaxError.chatVisitor",(event,xhr)=>{
                if(xhr.status===401){this.sessionExpired();}
            });
        }
        this.initCss();
        this.getUserInfo();
    }
});
